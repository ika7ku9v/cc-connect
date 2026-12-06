package telegram

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/chenhg5/cc-connect/core"
	"github.com/go-telegram/bot/models"
)

// enrichReplyContent extracts the quoted/original message from a Telegram reply
// and formats it so the AI agent can see the context of what the user is replying to.
// Returns the enriched content string, or empty string if this is not a reply.
func enrichReplyContent(msg *models.Message) string {
	if msg.ReplyToMessage == nil {
		return ""
	}

	original := msg.ReplyToMessage
	var parts []string

	// Extract text content from the original message
	if original.Text != "" {
		parts = append(parts, original.Text)
	} else if original.Caption != "" {
		parts = append(parts, original.Caption)
	}

	if original.Location != nil {
		parts = append(parts, fmt.Sprintf("[Location] Latitude: %.6f, Longitude: %.6f",
			original.Location.Latitude, original.Location.Longitude))
	}

	if len(original.Photo) > 0 {
		parts = append(parts, "[Image]")
	}

	if original.Document != nil {
		parts = append(parts, fmt.Sprintf("[File: %s]", original.Document.FileName))
	}

	if original.Voice != nil {
		parts = append(parts, "[Voice Message]")
	}

	if original.Audio != nil {
		parts = append(parts, fmt.Sprintf("[Audio: %s]", original.Audio.FileName))
	}

	if len(parts) == 0 {
		return ""
	}

	// Identify who wrote the original message
	fromName := "Unknown"
	if original.From != nil {
		fromName = original.From.FirstName
		if original.From.LastName != "" {
			fromName += " " + original.From.LastName
		}
		if original.From.Username != "" {
			fromName = "@" + original.From.Username
		}
	}

	return fmt.Sprintf("[Reply to %s]: %s", fromName, strings.Join(parts, " "))
}

// attachReplyMedia downloads the document or photo carried by the message
// the user is replying to and attaches it to msg, so the agent can open the
// quoted file instead of only seeing "[File: name]" (same idea as the Feishu
// quoted-file download in upstream #1560).
//
// Privacy gate (mirrors #1560): only files sent by the same user who wrote
// the reply, or by this bot, are downloaded. In a group, quoting another
// member's file does not pull its bytes.
//
// Returns a note for the agent's context when a download fails, so a missing
// attachment is visible rather than silently dropped; "" otherwise. The note
// omits the error text because HTTP errors embed the file URL, which carries
// the bot token; the error is logged instead.
func (p *Platform) attachReplyMedia(msg *core.Message, tgMsg *models.Message) string {
	orig := tgMsg.ReplyToMessage
	if orig == nil || (orig.Document == nil && len(orig.Photo) == 0) {
		return ""
	}
	if !p.replyMediaAllowed(tgMsg, orig) {
		slog.Info("telegram: quoted file not downloaded (sent by another user)", "msg_id", tgMsg.ID, "quoted_id", orig.ID)
		return ""
	}

	if orig.Document != nil {
		d := orig.Document
		data, err := p.downloadFile(d.FileID)
		if err != nil {
			slog.Warn("telegram: download quoted document failed", "file_name", d.FileName, "quoted_id", orig.ID, "error", core.RedactToken(err.Error(), p.token))
			return fmt.Sprintf("[Quoted file %s: download failed, ask the user to resend it]", d.FileName)
		}
		msg.Files = append(msg.Files, core.FileAttachment{MimeType: d.MimeType, Data: data, FileName: d.FileName})
		slog.Info("telegram: quoted document attached", "file_name", d.FileName, "size", len(data), "quoted_id", orig.ID)
		return ""
	}

	best := orig.Photo[len(orig.Photo)-1]
	data, err := p.downloadFile(best.FileID)
	if err != nil {
		slog.Warn("telegram: download quoted photo failed", "quoted_id", orig.ID, "error", core.RedactToken(err.Error(), p.token))
		return "[Quoted image: download failed, ask the user to resend it]"
	}
	msg.Images = append(msg.Images, core.ImageAttachment{MimeType: "image/jpeg", Data: data})
	slog.Info("telegram: quoted photo attached", "size", len(data), "quoted_id", orig.ID)
	return ""
}

// replyMediaAllowed reports whether the quoted message's file may be
// downloaded for the user who wrote tgMsg.
func (p *Platform) replyMediaAllowed(tgMsg, orig *models.Message) bool {
	if orig.From == nil {
		return false
	}
	if tgMsg.From != nil && orig.From.ID == tgMsg.From.ID {
		return true
	}
	p.mu.RLock()
	self := p.selfUser
	p.mu.RUnlock()
	return self != nil && orig.From.ID == self.ID
}
