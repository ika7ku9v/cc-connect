package telegram

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chenhg5/cc-connect/core"
	"github.com/go-telegram/bot/models"
)

// replyMediaPlatform serves getFile + file downloads for the file IDs in
// files (fileID → content) and records every downloaded path.
func replyMediaPlatform(t *testing.T, files map[string]string) (*Platform, *[]string, chan *core.Message) {
	t.Helper()
	var downloads []string
	p := newTelegramTestPlatform(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			_ = r.ParseMultipartForm(1 << 20)
			id := r.FormValue("file_id")
			if _, ok := files[id]; !ok {
				fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"Bad Request: invalid file_id"}`)
				return
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"file_id":%q,"file_unique_id":"u","file_path":"docs/%s"}}`, id, id)
		case strings.Contains(r.URL.Path, "/file/bot"):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			downloads = append(downloads, id)
			fmt.Fprint(w, files[id])
		default:
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		}
	})
	got := make(chan *core.Message, 1)
	p.handler = func(_ core.Platform, m *core.Message) { got <- m }
	return p, &downloads, got
}

func waitMsg(t *testing.T, got chan *core.Message) *core.Message {
	t.Helper()
	select {
	case m := <-got:
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("message not dispatched")
		return nil
	}
}

func userMsg(text string, reply *models.Message) *models.Message {
	return &models.Message{
		ID:             20,
		Text:           text,
		Chat:           models.Chat{ID: 100, Type: models.ChatTypePrivate},
		From:           &models.User{ID: 7, FirstName: "Bruce"},
		ReplyToMessage: reply,
	}
}

// Replying to a message that carries a document downloads the document and
// attaches it, so the agent can read it (previously only "[File: name]").
func TestDispatchMessage_ReplyToDocumentDownloadsFile(t *testing.T) {
	p, downloads, got := replyMediaPlatform(t, map[string]string{"DOC1": "# outline"})
	orig := &models.Message{
		ID:       10,
		Chat:     models.Chat{ID: 100, Type: models.ChatTypePrivate},
		From:     &models.User{ID: 7, FirstName: "Bruce"},
		Document: &models.Document{FileID: "DOC1", FileName: "ep123.md", MimeType: "text/markdown"},
	}
	tg := userMsg("revise this", orig)
	p.dispatchMessage(&core.Message{Content: "revise this", MessageID: "20"}, tg)

	m := waitMsg(t, got)
	if len(m.Files) != 1 {
		t.Fatalf("expected 1 attached file, got %d", len(m.Files))
	}
	f := m.Files[0]
	if f.FileName != "ep123.md" || string(f.Data) != "# outline" || f.MimeType != "text/markdown" {
		t.Errorf("unexpected file %+v (data %q)", f, f.Data)
	}
	if len(*downloads) != 1 {
		t.Errorf("expected 1 download, got %v", *downloads)
	}
	if !strings.Contains(m.ExtraContent, "[File: ep123.md]") {
		t.Errorf("reply context should still name the file, got %q", m.ExtraContent)
	}
}

// Replying to a photo downloads the largest size and attaches it as an image.
func TestDispatchMessage_ReplyToPhotoDownloadsImage(t *testing.T) {
	p, _, got := replyMediaPlatform(t, map[string]string{"SMALL": "s", "BIG": "big-jpeg"})
	orig := &models.Message{
		ID:    11,
		Chat:  models.Chat{ID: 100, Type: models.ChatTypePrivate},
		From:  &models.User{ID: 1, IsBot: true, FirstName: "Test"},
		Photo: []models.PhotoSize{{FileID: "SMALL"}, {FileID: "BIG"}},
	}
	p.dispatchMessage(&core.Message{Content: "what is this", MessageID: "21"}, userMsg("what is this", orig))

	m := waitMsg(t, got)
	if len(m.Images) != 1 || string(m.Images[0].Data) != "big-jpeg" {
		t.Fatalf("expected the largest photo attached, got %+v", m.Images)
	}
}

// In a group, a quoted file from another member is not downloaded (privacy:
// same rule as upstream Feishu #1560 — only the triggering user's own files,
// plus files the bot itself sent).
func TestDispatchMessage_ReplyToOtherUsersFileInGroupNotDownloaded(t *testing.T) {
	p, downloads, got := replyMediaPlatform(t, map[string]string{"DOC2": "secret"})
	orig := &models.Message{
		ID:       12,
		Chat:     models.Chat{ID: -5, Type: models.ChatTypeSupergroup},
		From:     &models.User{ID: 99, FirstName: "Other"},
		Document: &models.Document{FileID: "DOC2", FileName: "secret.txt"},
	}
	tg := userMsg("@testbot read it", orig)
	tg.Chat = models.Chat{ID: -5, Type: models.ChatTypeSupergroup}
	p.dispatchMessage(&core.Message{Content: "read it", MessageID: "22"}, tg)

	m := waitMsg(t, got)
	if len(m.Files) != 0 || len(*downloads) != 0 {
		t.Fatalf("other member's file must not be downloaded: files=%d downloads=%v", len(m.Files), *downloads)
	}
	if !strings.Contains(m.ExtraContent, "[File: secret.txt]") {
		t.Errorf("reply context should still name the file, got %q", m.ExtraContent)
	}
}

// A failed download keeps the message flowing and says so in the context
// instead of silently dropping the attachment.
func TestDispatchMessage_ReplyToDocumentDownloadFailureNoted(t *testing.T) {
	p, _, got := replyMediaPlatform(t, map[string]string{})
	orig := &models.Message{
		ID:       13,
		Chat:     models.Chat{ID: 100, Type: models.ChatTypePrivate},
		From:     &models.User{ID: 7, FirstName: "Bruce"},
		Document: &models.Document{FileID: "GONE", FileName: "big.zip"},
	}
	p.dispatchMessage(&core.Message{Content: "x", MessageID: "23"}, userMsg("x", orig))

	m := waitMsg(t, got)
	if len(m.Files) != 0 {
		t.Fatalf("expected no file, got %d", len(m.Files))
	}
	if !strings.Contains(m.ExtraContent, "download failed") {
		t.Errorf("expected a download-failed note in context, got %q", m.ExtraContent)
	}
}

// A reply to plain text makes no file API calls.
func TestDispatchMessage_ReplyToTextNoDownload(t *testing.T) {
	p, downloads, got := replyMediaPlatform(t, map[string]string{})
	orig := &models.Message{ID: 14, Text: "hello", From: &models.User{ID: 7}}
	p.dispatchMessage(&core.Message{Content: "y", MessageID: "24"}, userMsg("y", orig))
	m := waitMsg(t, got)
	if len(m.Files) != 0 || len(m.Images) != 0 || len(*downloads) != 0 {
		t.Fatalf("unexpected attachments: %+v", m)
	}
}
