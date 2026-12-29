package event

import (
	histservice "wa-bot/internal/modules/history/service"
	"wa-bot/internal/platform/whatsapp"

	"go.mau.fi/whatsmeow"

	"path/filepath"
	"slices"

	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
)

// applyEdit stores an edit (keeping the replaced text in the history) and tells
// the clients. An empty text is ignored: it would wipe the message.
func (h *WhatsAppEventHandler) applyEdit(chatID, targetID, newContent string, editedAtMs int64) {
	if h.msgStore == nil || targetID == "" || newContent == "" {
		fmt.Printf("[EDIT] Nothing to apply (target=%q, text %d bytes)\n", targetID, len(newContent))
		return
	}
	extra, err := h.msgStore.ApplyEdit(targetID, newContent, editedAtMs)
	if err != nil {
		fmt.Printf("[EDIT] Failed to apply edit to %s: %v\n", targetID, err)
		return
	}
	fmt.Printf("[EDIT] Applied edit to %s\n", targetID)
	if chat, changed := h.msgStore.SyncChatPreview(targetID, newContent); changed {
		h.broadcastChatEvent("chat_update", chat, map[string]interface{}{"lastMsg": newContent})
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_edited", map[string]interface{}{
			"chatId":  chatID,
			"id":      targetID,
			"content": newContent,
			"extra":   extra,
		})
	}
}

// handleProtocolChange applies "delete for everyone" and message edits. It
// runs before the duplicate check on purpose: these events refer to a message
// that is already stored, so they must never be dropped as duplicates.
func (h *WhatsAppEventHandler) handleProtocolChange(evt *events.Message) bool {
	if isAIMetadataOperation(evt.Message) {
		return true
	}
	chatID := evt.Info.Chat.String()
	if chatID == "status@broadcast" {
		return false
	}
	if evt.IsEdit || evt.Info.Edit == types.EditAttributeMessageEdit {
		fmt.Printf("[EDIT] event id=%s chat=%s fromMe=%v isEdit=%v fields=%v\n",
			evt.Info.ID, chatID, evt.Info.IsFromMe, evt.IsEdit, populatedFields(evt.Message))
	}

	// Handle Protocol Messages (Edit/Revoke)
	if evt.Message.GetProtocolMessage() != nil {
		pm := evt.Message.GetProtocolMessage()
		fmt.Printf("[PROTO] type=%v target=%s chat=%s fromMe=%v edit=%q isEdit=%v\n",
			pm.GetType(), pm.GetKey().GetID(), chatID, evt.Info.IsFromMe, evt.Info.Edit, evt.IsEdit)
		// Clients know a chat by the id the list shows (phone number when the
		// LID is mapped), so broadcast that one.
		eventChatID := chatID
		if h.msgStore != nil {
			eventChatID = h.msgStore.ResolveChatID(chatID)
		}
		if isRevoke(pm) {
			// Deleted for everyone: keep the message, flag it.
			targetID := pm.GetKey().GetID()
			revokedAt := evt.Info.Timestamp.UnixMilli()
			if h.msgStore != nil {
				if stored, err := h.msgStore.MarkMessageRevoked(targetID, revokedAt); err != nil {
					fmt.Printf("[REVOKE] Failed to flag %s: %v\n", targetID, err)
				} else if !stored {
					fmt.Printf("[REVOKE] %s is not stored, nothing to flag\n", targetID)
				}
			}
			if h.httpServer != nil {
				h.httpServer.BroadcastMessage("message_revoked", map[string]interface{}{
					"chatId":    eventChatID,
					"id":        targetID,
					"revokedAt": revokedAt,
				})
			}
			return true
		} else if isEdit(pm) {
			if extraction := chatsvc.ExtractRichResponse(evt.Message); extraction != nil {
				return h.handleRichResponse(evt, extraction)
			}
			h.applyEdit(eventChatID, pm.GetKey().GetID(), editedText(pm.GetEditedMessage()), pm.GetTimestampMS())
			return true
		} else if pm.GetType() == waProto.ProtocolMessage_EPHEMERAL_SETTING {
			h.applyDisappearingSetting(chatID, pm.GetEphemeralExpiration())
			return true
		}
	}

	// Newer clients send an edit as an encrypted payload instead of a
	// protocol message: decrypt it to get the new text.
	if secret := evt.Message.GetSecretEncryptedMessage(); secret != nil &&
		secret.GetSecretEncType() == waProto.SecretEncryptedMessage_MESSAGE_EDIT {
		eventChatID := chatID
		if h.msgStore != nil {
			eventChatID = h.msgStore.ResolveChatID(chatID)
		}
		var edited *waProto.Message
		if h.waClient != nil && h.waClient.CoreClient() != nil {
			var err error
			if edited, err = h.waClient.CoreClient().DecryptSecretEncryptedMessage(context.Background(), evt); err != nil {
				fmt.Printf("[EDIT] Failed to decrypt edit of %s: %v\n", secret.GetTargetMessageKey().GetID(), err)
				return true
			}
		}
		if editedText(edited) == "" {
			fmt.Printf("[EDIT] decrypted edit carries no text; fields=%v\n", populatedFields(edited))
		}
		h.applyEdit(eventChatID, secret.GetTargetMessageKey().GetID(), editedText(edited), evt.Info.Timestamp.UnixMilli())
		return true
	}
	return false
}

func (h *WhatsAppEventHandler) handleMessage(evt *events.Message) {
	if isAIMetadataOperation(evt.Message) {
		return
	}
	if h.handleProtocolChange(evt) {
		return
	}

	// Direct or wrapped AI rich responses (including BotForwardedMessage) are
	// handled before the duplicate check so out-of-order stream updates merge cleanly.
	if extraction := chatsvc.ExtractRichResponse(evt.Message); extraction != nil {
		h.handleRichResponse(evt, extraction)
		return
	}
	if unwrapped := chatsvc.UnwrapBotMessage(evt.Message); unwrapped != evt.Message {
		evt.Message = unwrapped
		evt.IsBotForwarded = true
	}

	// Linked-device echoes may follow messages already persisted by the send
	// handler. Ignore an existing ID, while allowing messages sent directly
	// from the paired phone to be stored through the normal chat path.
	if h.msgStore != nil && h.msgStore.HasMessage(evt.Info.ID) {
		fmt.Printf("[DEBUG] Skipping duplicate message: %s (chat=%s)\n", evt.Info.ID, evt.Info.Chat.String())
		return
	}

	// Extract JIDs
	var senderJID types.JID
	if evt.Info.IsFromMe {
		senderJID = evt.Info.Sender.ToNonAD()
		if senderJID.IsEmpty() && h.waClient != nil && h.waClient.CoreClient().Store.ID != nil {
			senderJID = h.waClient.CoreClient().Store.ID.ToNonAD()
		}
	} else if evt.Info.IsGroup {
		senderJID = evt.Info.Sender.ToNonAD()
		// If sender is LID, try to resolve to PN JID
		if senderJID.Server == "lid" {
			alt := evt.Info.SenderAlt.ToNonAD()
			if !alt.IsEmpty() && alt.Server == "s.whatsapp.net" {
				senderJID = alt
			} else if h.msgStore != nil {
				resolved := h.msgStore.ResolveChatID(senderJID.String())
				if resolved != senderJID.String() {
					senderJID, _ = types.ParseJID(resolved)
				}
			}
		}
	} else {
		senderJID = evt.Info.Chat.ToNonAD()
	}

	chatID := evt.Info.Chat.String()
	// Ignore WhatsApp Status updates
	if chatID == "status@broadcast" {
		return
	}

	senderName := evt.Info.PushName

	// If push name is missing, try to get from our contact store
	if senderName == "" && !evt.Info.IsFromMe && h.msgStore != nil {
		if storedName, err := h.msgStore.GetContactName(senderJID.String()); err == nil && storedName != "" {
			senderName = storedName
		}
	}

	// Update sender info in background (never let a bot's push name overwrite Muse / Meta AI).
	if h.msgStore != nil && h.waClient != nil && !evt.Info.IsFromMe && chatmodel.BotDisplayName(senderJID.String()) == "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			avatar, _ := h.waClient.GetProfilePictureInfo(ctx, senderJID.String())
			h.msgStore.SaveContact(&chatrepo.Contact{
				ID:     senderJID.String(),
				Name:   senderName,
				JID:    senderJID.String(),
				Avatar: avatar,
			})
		}()
	}

	// Extract message text
	var messageText string
	isMedia := false
	if evt.Message.ExtendedTextMessage != nil && evt.Message.ExtendedTextMessage.Text != nil {
		messageText = *evt.Message.ExtendedTextMessage.Text
	} else if evt.Message.ImageMessage != nil && evt.Message.ImageMessage.Caption != nil {
		messageText = *evt.Message.ImageMessage.Caption
		isMedia = true
	} else if evt.Message.VideoMessage != nil && evt.Message.VideoMessage.Caption != nil {
		messageText = *evt.Message.VideoMessage.Caption
		isMedia = true
	} else if evt.Message.DocumentMessage != nil && evt.Message.DocumentMessage.Caption != nil {
		messageText = *evt.Message.DocumentMessage.Caption
		isMedia = true
	} else if evt.Message.ImageMessage != nil || evt.Message.VideoMessage != nil || evt.Message.DocumentMessage != nil || evt.Message.StickerMessage != nil || evt.Message.AudioMessage != nil || evt.Message.GetAudioStickerMessage().GetMessage() != nil {
		isMedia = true
		messageText = evt.Message.GetConversation()
	} else if btnText := extractButtonReplyText(evt.Message); btnText != "" {
		messageText = btnText
	} else {
		messageText = evt.Message.GetConversation()
	}

	// 0. Filter out empty messages that are not media and carry no other
	// renderable payload (polls, locations, contacts, view-once wraps).
	hasPayload := isMedia ||
		pollCreation(evt.Message) != nil ||
		evt.Message.GetLocationMessage() != nil ||
		evt.Message.GetLiveLocationMessage() != nil ||
		evt.Message.GetContactMessage() != nil ||
		evt.Message.GetContactsArrayMessage() != nil ||
		evt.Message.GetViewOnceMessage().GetMessage() != nil ||
		evt.Message.GetViewOnceMessageV2().GetMessage() != nil ||
		evt.Message.GetViewOnceMessageV2Extension().GetMessage() != nil ||
		evt.Message.GetAlbumMessage() != nil ||
		evt.Message.GetInteractiveMessage() != nil
	if messageText == "" && !hasPayload {
		fmt.Printf("[DEBUG] Skipping empty message: %s (chat=%s) fields=%s\n", evt.Info.ID, evt.Info.Chat.String(), messageFieldNames(evt.Message))
		return
	}

	// Determine what name to show in the Sidebar
	displayChatName := ""
	if !evt.Info.IsGroup {
		if botName := chatmodel.BotDisplayName(chatID); botName != "" {
			displayChatName = h.botDisplayNameOrCustom(chatID, botName)
			if !evt.Info.IsFromMe {
				senderName = displayChatName
			}
		} else if evt.Info.IsFromMe {
			peerJID := evt.Info.Chat.ToNonAD()
			if h.msgStore != nil {
				displayChatName, _ = h.msgStore.GetContactName(peerJID.String())
			}
			if displayChatName == "" {
				displayChatName = peerJID.User
			}
		} else {
			displayChatName = senderName
		}
		if displayChatName == "" {
			displayChatName = senderJID.User
		}
	}

	// 1. Show message immediately
	h.showMessage(evt, senderJID, messageText, chatID, displayChatName, senderName)
	fmt.Printf("[MSG] Logged message: [%s] from=%s name=%s\n", chatID, senderJID.String(), senderName)

	// 2. Update group name/avatar in background if it's a group
	if evt.Info.IsGroup && h.waClient != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			groupInfo, err := h.waClient.GetGroupInfo(ctx, chatID)
			if err == nil && groupInfo != nil {
				avatarURL, _ := h.waClient.GetProfilePictureInfo(ctx, chatID)
				if h.msgStore != nil {
					if groupInfo.Name != "" {
						h.msgStore.UpdateChatName(chatID, groupInfo.Name)
					}
					if avatarURL != "" {
						h.msgStore.UpdateChatAvatar(chatID, avatarURL)
					}

					if h.httpServer != nil {
						h.httpServer.BroadcastMessage("chat_name_update", map[string]interface{}{
							"chatId": chatID,
							"name":   groupInfo.Name,
							"avatar": avatarURL,
						})
					}
				}
			}
		}()
	} else if h.waClient != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			avatarURL, err := h.waClient.GetProfilePictureInfo(ctx, chatID)
			if err == nil && avatarURL != "" && h.msgStore != nil {
				h.msgStore.UpdateChatAvatar(chatID, avatarURL)
			}
		}()
	}

	// Never feed bot messages into automated responders (AI companion or Lua triggers).
	if evt.Info.IsFromMe || isBotMessage(evt, senderJID) {
		return
	}

	// Dispatch to AI companion (fire-and-forget)
	if h.aiClient != nil && messageText != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			h.aiClient.Dispatch(ctx, chatID, senderJID.String(), senderName, messageText, evt.Info.ID, evt.Info.IsGroup)
		}()
	}

	// --- LOGIC BOT (RUN IN BACKGROUND WITH FILTERS) ---
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Printf("[PANIC] Panic in bot logic: %v\n", r)
			}
		}()

		msgTime := evt.Info.Timestamp
		now := time.Now()
		if now.Sub(msgTime) > 1*time.Minute {
			return
		}

		ctx := context.Background()
		h.processCommand(ctx, evt, senderJID, messageText, chatID)
	}()
}

func (h *WhatsAppEventHandler) showMessage(evt *events.Message, senderJID types.JID, messageText, chatID, chatName, senderName string) {
	fmt.Printf("[DEBUG] showMessage called: msgID=%s, IsFromMe=%v, chat=%s\n", evt.Info.ID, evt.Info.IsFromMe, chatID)
	ctx := context.Background()

	if h.msgStore != nil {
		msgType := "text"
		var mediaURL string
		var content string
		var extra chatrepo.MessageExtra

		// View-once media and audio stickers are wrapped in FutureProofMessage;
		// unwrap them so the regular media branches below handle the inner payload.
		payload := evt.Message
		if inner := payload.GetViewOnceMessageV2().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &chatrepo.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetViewOnceMessageV2Extension().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &chatrepo.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetViewOnceMessage().GetMessage(); inner != nil {
			payload = inner
			extra.ViewOnce = &chatrepo.ViewOnceMeta{MediaType: "image", Viewed: false}
		} else if inner := payload.GetAudioStickerMessage().GetMessage(); inner != nil {
			payload = inner
		}

		forwarded := false
		if ci := whatsapp.GetContextInfo(payload); ci != nil {
			forwarded = ci.GetIsForwarded()
			if len(ci.GetMentionedJID()) > 0 {
				extra.Mentions = append([]string(nil), ci.GetMentionedJID()...)
			}
			// A message sent under a disappearing timer is kept; we only note
			// when phones drop it. It also tells us the chat's current timer.
			if secs := ci.GetExpiration(); secs > 0 {
				extra.Disappearing = &chatrepo.DisappearingMeta{
					Seconds:   secs,
					ExpiresAt: evt.Info.Timestamp.UnixMilli() + int64(secs)*1000,
				}
				// Only fresh messages: a delayed older one must not undo a
				// timer that was switched off since.
				if !evt.Info.IsFromMe && time.Since(evt.Info.Timestamp) < 10*time.Minute {
					h.applyDisappearingSetting(chatID, secs)
				}
			}
			// A reply to a status quotes a message that is not in this chat.
			if ci.GetRemoteJID() == types.StatusBroadcastJID.String() && ci.GetStanzaID() != "" {
				if entry, err := h.statusStore.GetStatusByID(ci.GetStanzaID()); err == nil {
					extra.StatusReply = chatrepo.NewStatusReplyMeta(entry)
				} else {
					extra.StatusReply = &chatrepo.StatusReplyMeta{StatusID: ci.GetStanzaID(), Sender: ci.GetParticipant()}
				}
			}
		}

		// Child media belonging to a MEDIA_ALBUM parent is folded into the
		// parent album row instead of creating a standalone media bubble.
		if assoc := evt.Message.GetMessageContextInfo().GetMessageAssociation(); assoc != nil && assoc.GetAssociationType() == waProto.MessageAssociation_MEDIA_ALBUM {
			if parentKey := assoc.GetParentMessageKey(); parentKey != nil && parentKey.GetID() != "" {
				if h.handleAlbumChildMedia(ctx, evt, senderJID, chatID, chatName, senderName, parentKey.GetID()) {
					return
				}
			}
		}

		if payload.GetImageMessage() != nil {
			msgType = "image"
			img := payload.GetImageMessage()
			if extra.ViewOnce != nil {
				extra.ViewOnce.MediaType = "image"
			}
			msg := &chatmodel.IncomingMessage{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := ".jpg"
				if img.GetMimetype() == "image/png" {
					ext = ".png"
				} else if img.GetMimetype() == "image/webp" {
					ext = ".webp"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("img_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
				content = img.GetCaption()
			} else {
				content = img.GetCaption()
				if content == "" {
					content = "[Image]"
				}
			}
		} else if payload.GetStickerMessage() != nil {
			msgType = "sticker"
			sticker := payload.GetStickerMessage()
			msg := &chatmodel.IncomingMessage{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			stamp := time.Now().UnixMilli()
			safeSender := strings.ReplaceAll(senderJID.String(), "@", "_")
			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				filename := fmt.Sprintf("sticker_%d_%s.webp", stamp, safeSender)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
			}
			if audioMsg := sticker.GetAudioMessage(); audioMsg != nil {
				extra.StickerAudioDuration = audioMsg.GetSeconds()
				audioData, aErr := h.waClient.DownloadAudioMessage(ctx, audioMsg)
				if aErr == nil && len(audioData) > 0 {
					ext := ".ogg"
					if strings.Contains(audioMsg.GetMimetype(), "mpeg") || strings.Contains(audioMsg.GetMimetype(), "mp3") {
						ext = ".mp3"
					} else if strings.Contains(audioMsg.GetMimetype(), "mp4") || strings.Contains(audioMsg.GetMimetype(), "aac") {
						ext = ".m4a"
					}
					audioFile := fmt.Sprintf("sticker_audio_%d_%s%s", stamp, strings.ReplaceAll(safeSender, ".", "_"), ext)
					if _, sErr := h.storage.Save(ctx, audioFile, bytes.NewReader(audioData)); sErr == nil {
						extra.StickerAudioURL = fmt.Sprintf("/media/%s", audioFile)
					}
				}
				if extra.StickerAudioURL == "" {
					extra.StickerAudioURL = histservice.OnDemandStickerAudioURL(chatID, evt.Info.ID)
				}
			}
			content = "[Sticker]"
		} else if payload.GetVideoMessage() != nil {
			vid := payload.GetVideoMessage()
			if extra.ViewOnce != nil {
				extra.ViewOnce.MediaType = "video"
			}
			if vid.GetGifPlayback() {
				// WhatsApp represents GIFs as silent MP4 videos with the
				// gifPlayback flag set.
				msgType = "gif"
				extra.GIF = true
				content = vid.GetCaption()
				if content == "" {
					content = "[GIF]"
				}
			} else {
				msgType = "video"
				content = vid.GetCaption()
				if content == "" {
					content = "[Video]"
				}
			}
			safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(senderJID.String())
			stamp := time.Now().UnixMilli()
			if thumb := vid.GetJPEGThumbnail(); len(thumb) > 0 {
				name := fmt.Sprintf("vidthumb_%d_%s.jpg", stamp, safeJID)
				if _, err := h.storage.Save(ctx, name, bytes.NewReader(thumb)); err == nil {
					extra.Thumbnail = "/media/" + name
				}
			}
			// The video itself is fetched when it is opened (see below), so a
			// large one does not hold the message back.
		} else if payload.GetDocumentMessage() != nil {
			msgType = "document"
			doc := payload.GetDocumentMessage()
			msg := &chatmodel.IncomingMessage{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := filepath.Ext(doc.GetFileName())
				if ext == "" {
					ext = ".bin"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("doc_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
				content = doc.GetFileName()
				if content == "" {
					content = doc.GetTitle()
				}
			} else {
				content = doc.GetTitle()
				if content == "" {
					content = "[Document]"
				}
			}
		} else if payload.GetAudioMessage() != nil {
			audio := payload.GetAudioMessage()
			if audio.GetPTT() {
				msgType = "ptt"
			} else {
				msgType = "audio"
			}
			msg := &chatmodel.IncomingMessage{
				VMessage:  payload,
				Timestamp: evt.Info.Timestamp,
				IsGroup:   evt.Info.IsGroup,
				SenderJID: senderJID.String(),
			}

			data, _, err := h.waClient.DownloadMedia(ctx, msg)
			if err == nil && len(data) > 0 {
				ext := ".ogg"
				switch audio.GetMimetype() {
				case "audio/mpeg":
					ext = ".mp3"
				case "audio/mp4":
					ext = ".m4a"
				case "audio/opus":
					ext = ".opus"
				case "audio/wav":
					ext = ".wav"
				case "audio/webm":
					ext = ".webm"
				}
				safeJID := strings.ReplaceAll(senderJID.String(), "@", "_")
				safeJID = strings.ReplaceAll(safeJID, ".", "_")
				filename := fmt.Sprintf("audio_%d_%s%s", time.Now().UnixMilli(), safeJID, ext)

				if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err == nil {
					mediaURL = fmt.Sprintf("/media/%s", filename)
				}
			}
			content = "[Audio]"
			if audio.GetPTT() {
				content = "[Voice Message]"
			}
		} else if loc := payload.GetLocationMessage(); loc != nil {
			msgType = "location"
			extra.Location = &chatrepo.LocationMeta{
				Latitude:  loc.GetDegreesLatitude(),
				Longitude: loc.GetDegreesLongitude(),
				Name:      loc.GetName(),
				Address:   loc.GetAddress(),
			}
			content = strings.TrimSpace(loc.GetName() + " " + loc.GetAddress())
			if content == "" {
				content = "[Lokasi]"
			}
			if thumb := loc.GetJPEGThumbnail(); len(thumb) > 0 {
				if url := h.savePreviewBytes(ctx, thumb); url != "" {
					extra.Location.ThumbnailURL = url
				}
			}
		} else if ll := payload.GetLiveLocationMessage(); ll != nil {
			msgType = "location"
			extra.Location = &chatrepo.LocationMeta{
				Latitude:  ll.GetDegreesLatitude(),
				Longitude: ll.GetDegreesLongitude(),
				Live:      true,
			}
			content = "[Lokasi Langsung]"
			if caption := ll.GetCaption(); caption != "" {
				content = caption
			}
			if thumb := ll.GetJPEGThumbnail(); len(thumb) > 0 {
				if url := h.savePreviewBytes(ctx, thumb); url != "" {
					extra.Location.ThumbnailURL = url
				}
			}
		} else if cm := payload.GetContactMessage(); cm != nil {
			msgType = "contact"
			extra.Contact = &chatrepo.ContactMeta{
				DisplayName: cm.GetDisplayName(),
				Contacts: []chatrepo.ContactEntry{{
					DisplayName: cm.GetDisplayName(),
					VCard:       cm.GetVcard(),
				}},
			}
			content = cm.GetDisplayName()
			if content == "" {
				content = "[Kontak]"
			}
		} else if ca := payload.GetContactsArrayMessage(); ca != nil {
			msgType = "contact"
			entries := make([]chatrepo.ContactEntry, 0, len(ca.GetContacts()))
			for _, c := range ca.GetContacts() {
				entries = append(entries, chatrepo.ContactEntry{
					DisplayName: c.GetDisplayName(),
					VCard:       c.GetVcard(),
				})
			}
			extra.Contact = &chatrepo.ContactMeta{
				DisplayName: ca.GetDisplayName(),
				Contacts:    entries,
			}
			content = fmt.Sprintf("%s (%d kontak)", ca.GetDisplayName(), len(entries))
		} else if poll := pollCreation(payload); poll != nil {
			msgType = "poll"
			options := make([]chatrepo.PollOption, 0, len(poll.GetOptions()))
			for _, o := range poll.GetOptions() {
				options = append(options, chatrepo.PollOption{Name: o.GetOptionName()})
			}
			extra.Poll = &chatrepo.PollMeta{
				Question:    poll.GetName(),
				Options:     options,
				MultiSelect: poll.GetSelectableOptionsCount() > 1,
				Votes:       map[string][]string{},
			}
			content = "📊 " + poll.GetName()
		} else if payload.GetAlbumMessage() != nil {
			msgType = "album"
			extra.Album = &chatrepo.AlbumMeta{Items: []chatrepo.AlbumItemMeta{}}
			content = "[Album]"
		} else if im := payload.GetInteractiveMessage(); im != nil {
			msgType = "interactive"
			extra.Interactive = h.parseInteractiveMessage(ctx, evt.Info.Timestamp, evt.Info.IsGroup, senderJID, im)
			if extra.Interactive != nil && strings.TrimSpace(extra.Interactive.Body) != "" {
				content = extra.Interactive.Body
			} else {
				content = "[Interactive]"
			}
		} else {
			if btnDisplay := h.resolveButtonReplyDisplayText(payload); btnDisplay != "" {
				content = btnDisplay
			} else {
				content = messageText
			}
			if et := payload.GetExtendedTextMessage(); et != nil {
				if preview := h.extractLinkPreview(ctx, et); preview != nil {
					extra.LinkPreview = preview
				}
			}
		}

		from := senderJID.String()
		to := "me"
		status := "received"
		if evt.Info.IsFromMe {
			from = "me"
			to = chatID
			status = "sent"
		}
		msg := &chatrepo.Message{
			ID:          evt.Info.ID,
			ChatID:      chatID,
			From:        from,
			To:          to,
			Content:     content,
			Timestamp:   evt.Info.Timestamp.UnixMilli(),
			Status:      status,
			Type:        msgType,
			MediaURL:    mediaURL,
			IsAutomatic: false,
			SenderName:  senderName,
			ChatName:    chatName,
			Forwarded:   forwarded,
			ReplyToID: func() string {
				ctxInfo := whatsapp.GetContextInfo(payload)
				if ctxInfo != nil {
					return ctxInfo.GetStanzaID()
				}
				return ""
			}(),
		}
		if extra.Poll != nil || extra.Location != nil || extra.Contact != nil || extra.ViewOnce != nil || extra.GIF || extra.LinkPreview != nil || len(extra.Mentions) > 0 || extra.Disappearing != nil || extra.StatusReply != nil || extra.Thumbnail != "" || extra.StickerAudioURL != "" || extra.Album != nil || extra.Interactive != nil || extra.AI != nil {
			msg.Extra = &extra
		}
		// Keep the serialized original proto for lossless forwarding.
		if raw, err := proto.Marshal(evt.Message); err == nil {
			msg.RawProto = raw
		}
		// Media keeps what downloading its file needs. A file not stored now
		// (a video, or a failed download) is fetched when it is first opened,
		// or by the media download in Settings.
		if slices.Contains(chatrepo.MediaTypes, msg.Type) {
			if raw, err := histservice.MediaDescriptor(evt.Info.Chat, evt.Info.Sender, evt.Info.IsFromMe, evt.Info.ID, evt.Info.Timestamp, evt.Message); err == nil {
				msg.RawWeb = raw
				if msg.MediaURL == "" {
					msg.MediaURL = histservice.OnDemandMediaURL(msg.ChatID, msg.ID)
				}
			}
		}

		if !evt.Info.IsFromMe {
			h.stopBotTypingFor(chatID, senderJID.String())
		}
		if h.httpServer != nil {
			h.httpServer.SaveAndBroadcastMessage(msg)
		} else {
			h.msgStore.SaveMessage(msg)
		}
		if evt.Info.IsFromMe && h.msgStore.HasMessage(msg.ID) {
			h.ObserveOutgoing(msg)
		}
		if !evt.Info.IsFromMe {
			h.unarchiveOnIncoming(chatID)
		}
	}
}

// savePreviewBytes persists a sender-supplied thumbnail (JPEG bytes) to local
// storage and returns its /media URL, or "" on failure.
func (h *WhatsAppEventHandler) savePreviewBytes(ctx context.Context, thumb []byte) string {
	filename := fmt.Sprintf("preview_%d.jpg", time.Now().UnixNano())
	if _, err := h.storage.Save(ctx, filename, bytes.NewReader(thumb)); err != nil {
		return ""
	}
	return fmt.Sprintf("/media/%s", filename)
}

// extractLinkPreview reads the link preview metadata a sender attached to an
// ExtendedTextMessage (title/description/thumbnail) and materializes the
// thumbnail into local storage.
func (h *WhatsAppEventHandler) extractLinkPreview(ctx context.Context, et *waProto.ExtendedTextMessage) *chatrepo.LinkPreviewMeta {
	url := et.GetMatchedText()
	if url == "" {
		url = whatsapp.FirstURLInText(et.GetText())
	}
	if url == "" {
		return nil
	}
	meta := &chatrepo.LinkPreviewMeta{
		URL:         url,
		Title:       et.GetTitle(),
		Description: et.GetDescription(),
	}
	if thumb := et.GetJPEGThumbnail(); len(thumb) > 0 {
		meta.ThumbnailURL = h.savePreviewBytes(ctx, thumb)
	}
	return meta
}

// handleReaction applies an incoming ReactionMessage (from anyone, including
// echoes of our own reactions sent from the phone) onto the stored message
// and broadcasts the updated reaction list.
func (h *WhatsAppEventHandler) handleReaction(evt *events.Message, rm *waProto.ReactionMessage) {
	if h.msgStore == nil {
		return
	}
	targetID := rm.GetKey().GetID()
	if targetID == "" {
		return
	}

	reactor := evt.Info.Sender.ToNonAD()
	if reactor.Server != types.DefaultUserServer {
		if alt := evt.Info.SenderAlt.ToNonAD(); !alt.IsEmpty() && alt.Server == types.DefaultUserServer {
			reactor = alt
		} else if resolved := h.msgStore.ResolveChatID(reactor.String()); resolved != reactor.String() {
			reactor, _ = types.ParseJID(resolved)
		}
	}

	senderID := reactor.String()
	if evt.Info.IsFromMe {
		senderID = "me"
	}

	stored, err := h.msgStore.GetMessageByID(targetID)
	if err != nil {
		fmt.Printf("[REACTION] Target message %s not found: %v\n", targetID, err)
		return
	}

	reactions := chatrepo.ApplyReaction(stored.Reactions, senderID, rm.GetText())
	if err := h.msgStore.UpdateMessageReactions(targetID, reactions); err != nil {
		fmt.Printf("[REACTION] Failed to persist: %v\n", err)
		return
	}

	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_reaction", map[string]interface{}{
			"chatId":    h.msgStore.ResolveChatID(stored.ChatID),
			"id":        targetID,
			"reactions": reactions,
		})
	}
	fmt.Printf("[REACTION] %s -> %q on %s\n", senderID, rm.GetText(), targetID)
}

// handlePollUpdate decrypts an incoming poll vote, maps the selected option
// hashes back to names, and stores/broadcasts the updated tally.
func (h *WhatsAppEventHandler) handlePollUpdate(evt *events.Message) {
	if h.msgStore == nil {
		return
	}
	pu := evt.Message.GetPollUpdateMessage()
	pollID := pu.GetPollCreationMessageKey().GetID()
	if pollID == "" {
		return
	}

	stored, err := h.msgStore.GetMessageByID(pollID)
	if err != nil || stored.Extra == nil || stored.Extra.Poll == nil {
		fmt.Printf("[POLL] Vote for unknown poll %s: %v\n", pollID, err)
		return
	}

	vote, err := h.waClient.CoreClient().DecryptPollVote(context.Background(), evt)
	if err != nil {
		fmt.Printf("[POLL] Failed to decrypt vote: %v\n", err)
		return
	}

	optionNames := make([]string, len(stored.Extra.Poll.Options))
	for i, o := range stored.Extra.Poll.Options {
		optionNames[i] = o.Name
	}
	hashes := whatsmeow.HashPollOptions(optionNames)
	selected := make([]string, 0, len(vote.GetSelectedOptions()))
	for _, selHash := range vote.GetSelectedOptions() {
		for i, h2 := range hashes {
			if bytes.Equal(h2, selHash) {
				selected = append(selected, optionNames[i])
			}
		}
	}

	voter := evt.Info.Sender.ToNonAD().String()
	if evt.Info.IsFromMe {
		voter = "me"
	}
	if stored.Extra.Poll.Votes == nil {
		stored.Extra.Poll.Votes = map[string][]string{}
	}
	if len(selected) == 0 {
		delete(stored.Extra.Poll.Votes, voter)
	} else {
		stored.Extra.Poll.Votes[voter] = selected
	}

	if err := h.msgStore.UpdateMessageExtra(pollID, stored.Extra); err != nil {
		fmt.Printf("[POLL] Failed to persist vote: %v\n", err)
		return
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("poll_update", map[string]interface{}{
			"chatId": h.msgStore.ResolveChatID(stored.ChatID),
			"id":     pollID,
			"extra":  stored.Extra,
		})
	}
	fmt.Printf("[POLL] %s voted %v on %s\n", voter, selected, pollID)
}
