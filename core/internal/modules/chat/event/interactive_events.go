package event

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"google.golang.org/protobuf/reflect/protoreflect"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
)

// messageFieldNames lists which top-level fields a message carries, so skipped
// messages can be told apart in the log.
func messageFieldNames(msg *waProto.Message) string {
	var names []string
	msg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		names = append(names, string(fd.Name()))
		return true
	})
	return strings.Join(names, ",")
}

// extractButtonReplyText extracts the selected button ID (falling back to its
// display text) from incoming WhatsApp button/interactive reply messages so
// Lua triggers can match button taps just like text commands.
func extractButtonReplyText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	if r := msg.GetTemplateButtonReplyMessage(); r != nil {
		if id := strings.TrimSpace(r.GetSelectedID()); id != "" {
			return id
		}
		return strings.TrimSpace(r.GetSelectedDisplayText())
	}
	if r := msg.GetButtonsResponseMessage(); r != nil {
		if id := strings.TrimSpace(r.GetSelectedButtonID()); id != "" {
			return id
		}
		return strings.TrimSpace(r.GetSelectedDisplayText())
	}
	if r := msg.GetListResponseMessage(); r != nil {
		if sr := r.GetSingleSelectReply(); sr != nil {
			if id := strings.TrimSpace(sr.GetSelectedRowID()); id != "" {
				return id
			}
		}
		return strings.TrimSpace(r.GetTitle())
	}
	if r := msg.GetInteractiveResponseMessage(); r != nil {
		if nf := r.GetNativeFlowResponseMessage(); nf != nil {
			if raw := strings.TrimSpace(nf.GetParamsJSON()); raw != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					if id, ok := parsed["id"].(string); ok && strings.TrimSpace(id) != "" {
						return strings.TrimSpace(id)
					}
					if id, ok := parsed["selectedRowId"].(string); ok && strings.TrimSpace(id) != "" {
						return strings.TrimSpace(id)
					}
				}
			}
		}
		if body := r.GetBody(); body != nil {
			return strings.TrimSpace(body.GetText())
		}
	}
	return ""
}

// resolveButtonReplyDisplayText extracts the human-readable label for incoming
// button/list/interactive replies so chat UIs display the button label rather
// than raw IDs like "btn_1". If an interactive response only includes a raw ID,
// it falls back to looking up the label from the quoted interactive message.
func (h *WhatsAppEventHandler) resolveButtonReplyDisplayText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	if r := msg.GetTemplateButtonReplyMessage(); r != nil {
		if label := strings.TrimSpace(r.GetSelectedDisplayText()); label != "" {
			return label
		}
		return strings.TrimSpace(r.GetSelectedID())
	}
	if r := msg.GetButtonsResponseMessage(); r != nil {
		if label := strings.TrimSpace(r.GetSelectedDisplayText()); label != "" {
			return label
		}
		return strings.TrimSpace(r.GetSelectedButtonID())
	}
	if r := msg.GetListResponseMessage(); r != nil {
		if label := strings.TrimSpace(r.GetTitle()); label != "" {
			return label
		}
		if sr := r.GetSingleSelectReply(); sr != nil {
			return strings.TrimSpace(sr.GetSelectedRowID())
		}
		return ""
	}
	if r := msg.GetInteractiveResponseMessage(); r != nil {
		if body := r.GetBody(); body != nil {
			if text := strings.TrimSpace(body.GetText()); text != "" {
				return text
			}
		}
		var rawID string
		if nf := r.GetNativeFlowResponseMessage(); nf != nil {
			if raw := strings.TrimSpace(nf.GetParamsJSON()); raw != "" {
				var parsed map[string]interface{}
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					for _, key := range []string{"display_text", "title", "text"} {
						if v, ok := parsed[key].(string); ok && strings.TrimSpace(v) != "" {
							return strings.TrimSpace(v)
						}
					}
					for _, key := range []string{"id", "selectedRowId"} {
						if v, ok := parsed[key].(string); ok && strings.TrimSpace(v) != "" {
							rawID = strings.TrimSpace(v)
							break
						}
					}
				}
			}
		}
		if rawID != "" {
			if label := h.lookupInteractiveButtonLabel(r.GetContextInfo(), rawID); label != "" {
				return label
			}
			return rawID
		}
	}
	return ""
}

func (h *WhatsAppEventHandler) lookupInteractiveButtonLabel(ci *waProto.ContextInfo, buttonID string) string {
	if ci == nil || buttonID == "" {
		return ""
	}
	if qim := ci.GetQuotedMessage().GetInteractiveMessage(); qim != nil {
		if label := findInteractiveProtoLabel(qim, buttonID); label != "" {
			return label
		}
	}
	if stanzaID := strings.TrimSpace(ci.GetStanzaID()); stanzaID != "" && h.msgStore != nil {
		if quoted, err := h.msgStore.GetMessageByID(stanzaID); err == nil && quoted != nil && quoted.Extra != nil && quoted.Extra.Interactive != nil {
			if label := findInteractiveMetaLabel(quoted.Extra.Interactive, buttonID); label != "" {
				return label
			}
		}
	}
	return ""
}

func findInteractiveProtoLabel(im *waProto.InteractiveMessage, buttonID string) string {
	if im == nil {
		return ""
	}
	if nf := im.GetNativeFlowMessage(); nf != nil {
		for _, b := range parseNativeFlowButtons(nf) {
			if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
				return label
			}
		}
	}
	if car := im.GetCarouselMessage(); car != nil {
		for _, card := range car.GetCards() {
			if cnf := card.GetNativeFlowMessage(); cnf != nil {
				for _, b := range parseNativeFlowButtons(cnf) {
					if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
						return label
					}
				}
			}
		}
	}
	return ""
}

func findInteractiveMetaLabel(meta *chatrepo.InteractiveMeta, buttonID string) string {
	if meta == nil {
		return ""
	}
	for _, b := range meta.Buttons {
		if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
			return label
		}
	}
	for _, card := range meta.Cards {
		for _, b := range card.Buttons {
			if label := matchInteractiveButtonLabel(b, buttonID); label != "" {
				return label
			}
		}
	}
	return ""
}

func matchInteractiveButtonLabel(b chatrepo.InteractiveButtonMeta, buttonID string) string {
	if b.ID == buttonID && strings.TrimSpace(b.Text) != "" {
		return strings.TrimSpace(b.Text)
	}
	for _, sec := range b.Sections {
		for _, row := range sec.Rows {
			if row.ID == buttonID && strings.TrimSpace(row.Title) != "" {
				return strings.TrimSpace(row.Title)
			}
		}
	}
	return ""
}

func (h *WhatsAppEventHandler) handleAlbumChildMedia(ctx context.Context, evt *events.Message, senderJID types.JID, chatID, chatName, senderName, parentID string) bool {
	if h.msgStore == nil || h.storage == nil {
		return false
	}
	payload := evt.Message
	var item chatrepo.AlbumItemMeta
	item.MsgID = evt.Info.ID

	safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
	stamp := time.Now().UnixMilli()

	if img := payload.GetImageMessage(); img != nil {
		item.MediaType = "image"
		item.Caption = img.GetCaption()
		msg := &chatmodel.IncomingMessage{
			VMessage:  payload,
			Timestamp: evt.Info.Timestamp,
			IsGroup:   evt.Info.IsGroup,
			SenderJID: senderJID.String(),
		}
		if data, _, err := h.waClient.DownloadMedia(ctx, msg); err == nil && len(data) > 0 {
			ext := ".jpg"
			if img.GetMimetype() == "image/png" {
				ext = ".png"
			} else if img.GetMimetype() == "image/webp" {
				ext = ".webp"
			}
			filename := fmt.Sprintf("album_img_%d_%s%s", stamp, safeJID, ext)
			if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
				item.MediaURL = "/media/" + filename
			}
		}
	} else if vid := payload.GetVideoMessage(); vid != nil {
		item.MediaType = "video"
		item.Caption = vid.GetCaption()
		if thumb := vid.GetJPEGThumbnail(); len(thumb) > 0 {
			thumbName := fmt.Sprintf("album_vidthumb_%d_%s.jpg", stamp, safeJID)
			if _, err := h.storage.Save(ctx, thumbName, bytes.NewReader(thumb)); err == nil {
				item.Thumbnail = "/media/" + thumbName
			}
		}
		msg := &chatmodel.IncomingMessage{
			VMessage:  payload,
			Timestamp: evt.Info.Timestamp,
			IsGroup:   evt.Info.IsGroup,
			SenderJID: senderJID.String(),
		}
		if data, _, err := h.waClient.DownloadMedia(ctx, msg); err == nil && len(data) > 0 {
			filename := fmt.Sprintf("album_vid_%d_%s.mp4", stamp, safeJID)
			if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
				item.MediaURL = "/media/" + filename
			}
		}
	} else {
		return false
	}

	parent, err := h.msgStore.GetMessageByID(parentID)
	if err != nil || parent == nil {
		from := senderJID.String()
		to := "me"
		status := "received"
		if evt.Info.IsFromMe {
			from = "me"
			to = chatID
			status = "sent"
		}
		content := item.Caption
		if content == "" {
			content = "[Album]"
		}
		parent = &chatrepo.Message{
			ID:         parentID,
			ChatID:     chatID,
			From:       from,
			To:         to,
			Content:    content,
			Timestamp:  evt.Info.Timestamp.UnixMilli(),
			Status:     status,
			Type:       "album",
			SenderName: senderName,
			ChatName:   chatName,
			Extra: &chatrepo.MessageExtra{
				Album: &chatrepo.AlbumMeta{Items: []chatrepo.AlbumItemMeta{item}},
			},
		}
		if h.httpServer != nil {
			h.httpServer.SaveAndBroadcastMessage(parent)
		} else {
			_ = h.msgStore.SaveMessage(parent)
		}
		return true
	}

	if parent.Extra == nil {
		parent.Extra = &chatrepo.MessageExtra{}
	}
	if parent.Extra.Album == nil {
		parent.Extra.Album = &chatrepo.AlbumMeta{}
	}
	for _, existing := range parent.Extra.Album.Items {
		if existing.MsgID == item.MsgID && item.MsgID != "" {
			return true
		}
	}
	parent.Extra.Album.Items = append(parent.Extra.Album.Items, item)
	if err := h.msgStore.UpdateMessageExtra(parentID, parent.Extra); err != nil {
		return true
	}
	if item.Caption != "" && (parent.Content == "" || parent.Content == "[Album]") {
		_ = h.msgStore.UpdateMessageContent(parentID, item.Caption)
		parent.Content = item.Caption
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("album_update", map[string]interface{}{
			"chatId":  h.msgStore.ResolveChatID(parent.ChatID),
			"id":      parentID,
			"content": parent.Content,
			"extra":   parent.Extra,
		})
	}
	return true
}

func (h *WhatsAppEventHandler) parseInteractiveMessage(ctx context.Context, ts time.Time, isGroup bool, senderJID types.JID, im *waProto.InteractiveMessage) *chatrepo.InteractiveMeta {
	if im == nil {
		return nil
	}
	meta := &chatrepo.InteractiveMeta{
		Kind: "buttons",
	}
	if body := im.GetBody(); body != nil {
		meta.Body = body.GetText()
	}
	if footer := im.GetFooter(); footer != nil {
		meta.Footer = footer.GetText()
	}
	if hdr := im.GetHeader(); hdr != nil {
		meta.HeaderTitle = hdr.GetTitle()
		if img := hdr.GetImageMessage(); img != nil {
			meta.HeaderMediaType = "image"
			if url := h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{ImageMessage: img}, ".jpg"); url != "" {
				meta.HeaderMediaURL = url
			}
		} else if vid := hdr.GetVideoMessage(); vid != nil {
			meta.HeaderMediaType = "video"
			if url := h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{VideoMessage: vid}, ".mp4"); url != "" {
				meta.HeaderMediaURL = url
			}
		}
	}

	if nf := im.GetNativeFlowMessage(); nf != nil {
		buttons := parseNativeFlowButtons(nf)
		meta.Buttons = buttons
		for _, b := range buttons {
			if b.Type == "single_select" {
				meta.Kind = "list"
				break
			}
		}
	} else if car := im.GetCarouselMessage(); car != nil {
		meta.Kind = "carousel"
		for _, card := range car.GetCards() {
			cMeta := chatrepo.InteractiveCardMeta{}
			if b := card.GetBody(); b != nil {
				cMeta.Body = b.GetText()
			}
			if f := card.GetFooter(); f != nil {
				cMeta.Footer = f.GetText()
			}
			if hdr := card.GetHeader(); hdr != nil {
				cMeta.Title = hdr.GetTitle()
				if img := hdr.GetImageMessage(); img != nil {
					cMeta.HeaderMediaType = "image"
					cMeta.HeaderMediaURL = h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{ImageMessage: img}, ".jpg")
				} else if vid := hdr.GetVideoMessage(); vid != nil {
					cMeta.HeaderMediaType = "video"
					cMeta.HeaderMediaURL = h.downloadHeaderMedia(ctx, ts, isGroup, senderJID, &waProto.Message{VideoMessage: vid}, ".mp4")
				}
			}
			if cnf := card.GetNativeFlowMessage(); cnf != nil {
				cMeta.Buttons = parseNativeFlowButtons(cnf)
			}
			meta.Cards = append(meta.Cards, cMeta)
		}
	}
	return meta
}

func (h *WhatsAppEventHandler) downloadHeaderMedia(ctx context.Context, ts time.Time, isGroup bool, senderJID types.JID, msgProto *waProto.Message, ext string) string {
	if h.storage == nil {
		return ""
	}
	msg := &chatmodel.IncomingMessage{
		VMessage:  msgProto,
		Timestamp: ts,
		IsGroup:   isGroup,
		SenderJID: senderJID.String(),
	}
	data, _, err := h.waClient.DownloadMedia(ctx, msg)
	if err != nil || len(data) == 0 {
		return ""
	}
	safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
	name := fmt.Sprintf("nf_%d_%s%s", time.Now().UnixNano(), safeJID, ext)
	if _, err := h.storage.Save(ctx, name, bytes.NewReader(data)); err != nil {
		return ""
	}
	return "/media/" + name
}

func parseNativeFlowButtons(nf *waProto.InteractiveMessage_NativeFlowMessage) []chatrepo.InteractiveButtonMeta {
	if nf == nil {
		return nil
	}
	out := make([]chatrepo.InteractiveButtonMeta, 0, len(nf.GetButtons()))
	for _, b := range nf.GetButtons() {
		name := strings.TrimSpace(b.GetName())
		if name == "cta_call" {
			continue
		}
		var parsed map[string]interface{}
		_ = json.Unmarshal([]byte(b.GetButtonParamsJSON()), &parsed)
		str := func(k string) string {
			if v, ok := parsed[k].(string); ok {
				return v
			}
			return ""
		}
		switch name {
		case "quick_reply":
			out = append(out, chatrepo.InteractiveButtonMeta{
				Type: "quick_reply",
				ID:   str("id"),
				Text: str("display_text"),
			})
		case "cta_url":
			out = append(out, chatrepo.InteractiveButtonMeta{
				Type: "cta_url",
				Text: str("display_text"),
				URL:  str("url"),
			})
		case "cta_copy":
			out = append(out, chatrepo.InteractiveButtonMeta{
				Type:     "cta_copy",
				Text:     str("display_text"),
				CopyCode: str("copy_code"),
			})
		case "single_select":
			var sections []chatrepo.InteractiveSectionMeta
			if rawSecs, ok := parsed["sections"].([]interface{}); ok {
				for _, rs := range rawSecs {
					secMap, ok := rs.(map[string]interface{})
					if !ok {
						continue
					}
					sec := chatrepo.InteractiveSectionMeta{}
					if t, ok := secMap["title"].(string); ok {
						sec.Title = t
					}
					if rawRows, ok := secMap["rows"].([]interface{}); ok {
						for _, rr := range rawRows {
							rowMap, ok := rr.(map[string]interface{})
							if !ok {
								continue
							}
							row := chatrepo.InteractiveRowMeta{}
							if v, ok := rowMap["id"].(string); ok {
								row.ID = v
							}
							if v, ok := rowMap["title"].(string); ok {
								row.Title = v
							}
							if v, ok := rowMap["description"].(string); ok {
								row.Description = v
							}
							sec.Rows = append(sec.Rows, row)
						}
					}
					sections = append(sections, sec)
				}
			}
			out = append(out, chatrepo.InteractiveButtonMeta{
				Type:     "single_select",
				Text:     str("title"),
				Sections: sections,
			})
		}
	}
	return out
}
