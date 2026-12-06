package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newAskQAttachmentState builds an engine with one pending AskUserQuestion
// whose session agent reports workDir, mirroring a Telegram chat waiting on
// an option card.
func newAskQAttachmentState(t *testing.T, workDir string) (*Engine, *stubPlatformEngine, *recordingAgentSession) {
	t.Helper()
	e := newTestEngine()
	p := &stubPlatformEngine{n: "test"}
	rec := &recordingAgentSession{}
	state := &interactiveState{
		agentSession: rec,
		agent:        &stubWorkDirAgent{workDir: workDir},
		platform:     p,
		replyCtx:     "ctx",
		pending: &pendingPermission{
			RequestID: "req-1",
			ToolName:  "AskUserQuestion",
			ToolInput: map[string]any{
				"questions": []any{map[string]any{"question": "Which database?"}},
			},
			Questions: testQuestions(),
			Resolved:  make(chan struct{}),
		},
	}
	e.interactiveMu.Lock()
	e.interactiveStates["test:chat:user1"] = state
	e.interactiveMu.Unlock()
	return e, p, rec
}

func askQAnswer(t *testing.T, rec *recordingAgentSession) string {
	t.Helper()
	if rec.calls != 1 {
		t.Fatalf("expected 1 RespondPermission call, got %d", rec.calls)
	}
	answers, ok := rec.lastResult.UpdatedInput["answers"].(map[string]any)
	if !ok {
		t.Fatal("expected answers in updatedInput")
	}
	ans, _ := answers["Which database?"].(string)
	return ans
}

// A file sent while an AskUserQuestion is pending must reach the agent: the
// caption is the answer and the saved file path is appended to it. Before the
// fix the caption was used as the answer and the file bytes were discarded.
func TestHandlePendingPermission_AskUserQuestion_FileWithCaptionKeepsAttachment(t *testing.T) {
	workDir := t.TempDir()
	e, p, rec := newAskQAttachmentState(t, workDir)

	msg := &Message{
		SessionKey: "test:chat:user1",
		UserID:     "user1",
		MessageID:  "12531",
		Content:    "see this outline",
		Files:      []FileAttachment{{MimeType: "text/markdown", Data: []byte("# EP123"), FileName: "ep123.md"}},
		ReplyCtx:   "ctx",
	}
	if !e.handlePendingPermission(p, msg, msg.Content, "") {
		t.Fatal("expected handlePendingPermission to return true")
	}

	ans := askQAnswer(t, rec)
	want := filepath.Join(workDir, ".cc-connect", "attachments", "12531", "ep123.md")
	if !strings.HasPrefix(ans, "see this outline") {
		t.Errorf("answer should start with the caption, got %q", ans)
	}
	if !strings.Contains(ans, want) {
		t.Errorf("answer should reference saved file %s, got %q", want, ans)
	}
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("attachment not saved: %v", err)
	}
	if string(data) != "# EP123" {
		t.Errorf("saved content = %q", data)
	}
}

// A file with no caption must still answer the pending question (with the
// file path) instead of falling through to the normal message path, where it
// would queue behind the blocked turn and leave the question unanswered.
func TestHandlePendingPermission_AskUserQuestion_FileOnlyAnswersWithPath(t *testing.T) {
	workDir := t.TempDir()
	e, p, rec := newAskQAttachmentState(t, workDir)

	msg := &Message{
		SessionKey: "test:chat:user1",
		UserID:     "user1",
		MessageID:  "777",
		Files:      []FileAttachment{{MimeType: "application/pdf", Data: []byte("%PDF"), FileName: "spec.pdf"}},
		ReplyCtx:   "ctx",
	}
	if !e.handlePendingPermission(p, msg, "", "") {
		t.Fatal("expected a file-only message to answer the pending question")
	}
	ans := askQAnswer(t, rec)
	want := filepath.Join(workDir, ".cc-connect", "attachments", "777", "spec.pdf")
	if !strings.Contains(ans, want) {
		t.Errorf("answer should reference saved file %s, got %q", want, ans)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("attachment not saved: %v", err)
	}
}

// Photos sent while a question is pending are saved and referenced as images.
func TestHandlePendingPermission_AskUserQuestion_PhotoSavedAsImage(t *testing.T) {
	workDir := t.TempDir()
	e, p, rec := newAskQAttachmentState(t, workDir)

	msg := &Message{
		SessionKey: "test:chat:user1",
		UserID:     "user1",
		MessageID:  "888",
		Content:    "like this",
		Images:     []ImageAttachment{{MimeType: "image/jpeg", Data: []byte{0xff, 0xd8}}},
		ReplyCtx:   "ctx",
	}
	if !e.handlePendingPermission(p, msg, msg.Content, "") {
		t.Fatal("expected handlePendingPermission to return true")
	}
	ans := askQAnswer(t, rec)
	dir := filepath.Join(workDir, ".cc-connect", "attachments", "888")
	if !strings.Contains(ans, dir+string(filepath.Separator)) || !strings.Contains(ans, ".jpg") {
		t.Errorf("answer should reference a saved .jpg under %s, got %q", dir, ans)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 saved image in %s, got %v (err %v)", dir, entries, err)
	}
}

// Plain text answers are unchanged: no attachment suffix is added.
func TestHandlePendingPermission_AskUserQuestion_TextOnlyUnchanged(t *testing.T) {
	e, p, rec := newAskQAttachmentState(t, t.TempDir())
	msg := &Message{SessionKey: "test:chat:user1", UserID: "user1", Content: "2", ReplyCtx: "ctx"}
	if !e.handlePendingPermission(p, msg, "2", "") {
		t.Fatal("expected handlePendingPermission to return true")
	}
	if ans := askQAnswer(t, rec); ans != "SQLite" {
		t.Errorf("answer = %q, want SQLite", ans)
	}
}
