package event

import (
	"context"
	"fmt"
	"os"
	"strings"
	"wa-bot/internal/platform/whatsapp"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	chatmodel "wa-bot/internal/modules/chat/model"
)

func (h *WhatsAppEventHandler) processCommand(ctx context.Context, evt *events.Message, senderJID types.JID, messageText, chatID string) {
	if isBotMessage(evt, senderJID) {
		return
	}
	msgType := "text"
	mediaURL := ""
	fileName := ""

	payload := evt.Message
	if inner := payload.GetAudioStickerMessage().GetMessage(); inner != nil {
		payload = inner
	}

	if payload.GetStickerMessage() != nil {
		msgType = "sticker"
	} else if payload.GetImageMessage() != nil {
		msgType = "image"
	} else if payload.GetVideoMessage() != nil {
		msgType = "video"
	} else if doc := payload.GetDocumentMessage(); doc != nil {
		msgType = "document"
		fileName = strings.TrimSpace(doc.GetFileName())
		if fileName == "" {
			fileName = strings.TrimSpace(doc.GetTitle())
		}
	} else if payload.GetAudioMessage() != nil {
		if payload.GetAudioMessage().GetPTT() {
			msgType = "ptt"
		} else {
			msgType = "audio"
		}
	}

	if h.msgStore != nil && evt.Info.ID != "" {
		if stored, err := h.msgStore.GetMessageByID(evt.Info.ID); err == nil && stored != nil {
			if stored.MediaURL != "" {
				mediaURL = stored.MediaURL
			}
			if stored.Type != "" && msgType == "text" {
				msgType = stored.Type
			}
		}
	}

	replyToID := ""
	if ci := whatsapp.GetContextInfo(payload); ci != nil {
		replyToID = strings.TrimSpace(ci.GetStanzaID())
	}
	var quoted *chatmodel.QuotedMessage
	if replyToID != "" && h.msgStore != nil {
		if qMsg, err := h.msgStore.GetMessageByID(replyToID); err == nil && qMsg != nil {
			qFileName := ""
			if qMsg.Type == "document" && strings.TrimSpace(qMsg.Content) != "" && qMsg.Content != "[Document]" {
				qFileName = strings.TrimSpace(qMsg.Content)
			}
			quoted = &chatmodel.QuotedMessage{
				ID:        qMsg.ID,
				SenderJID: qMsg.From,
				Text:      qMsg.Content,
				Type:      qMsg.Type,
				MediaURL:  qMsg.MediaURL,
				FileName:  qFileName,
			}
		}
	}

	msg := &chatmodel.IncomingMessage{
		ID:         evt.Info.ID,
		ChatID:     chatID,
		Text:       messageText,
		Type:       msgType,
		MediaURL:   mediaURL,
		FileName:   fileName,
		ReplyToID:  replyToID,
		Quoted:     quoted,
		VMessage:   evt.Message,
		Timestamp:  evt.Info.Timestamp,
		IsGroup:    evt.Info.IsGroup,
		SenderJID:  senderJID.String(),
		SenderLID:  evt.Info.Sender.ToNonAD().String(),
		SenderName: evt.Info.PushName,
	}

	// Try to get actual LID if available
	if evt.Info.Sender.Server == types.MessengerServer {
		msg.SenderLID = evt.Info.Sender.String()
	}

	// Check Lua Triggers
	if h.luaService != nil {
		matched, err := h.luaService.ExecuteTriggers(ctx, msg)
		if err != nil {
			fmt.Printf("[LUA] Failed to execute triggers for chat=%s msg=%s: %v\n", chatID, evt.Info.ID, err)
		} else if matched {
			fmt.Printf("[LUA] Lua Trigger Matched for: %s\n", messageText)
			return
		}
	}

	// Unknown Command Fallback (Optional)
	if strings.HasPrefix(messageText, "!") && !evt.Info.IsGroup {
		// h.waClient.SendMessageToJID(ctx, senderJID, "Unknown Command. Please use triggers configured in Dashboard.", true)
	}
}

func (h *WhatsAppEventHandler) isFromAllowedGroups(vInfo *types.MessageInfo) bool {
	adminGroups := strings.Split(os.Getenv("ADMIN_GROUPS_JID"), ",")
	groupJID := vInfo.Chat.String()
	for _, allowedGroup := range adminGroups {
		if strings.EqualFold(strings.TrimSpace(allowedGroup), groupJID) {
			return true
		}
	}
	return false
}
