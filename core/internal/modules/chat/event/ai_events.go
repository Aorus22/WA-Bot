package event

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	waWeb "go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	histservice "wa-bot/internal/modules/history/service"
	"wa-bot/internal/platform/whatsapp"
)

const (
	aiHistoryRepairName = "ai_history_repair_v1"
	maxAIImageBytes     = 15 << 20
)

// AIHistoryRepairStats summarizes a run of RepairAIHistory.
type AIHistoryRepairStats struct {
	CandidatesScanned int
	RichResponses     int
	BotRows           int
	RecoveredVisible  int
	RecoveredHidden   int
	AlbumsCreated     int
	AlbumItemsAdded   int
	Skipped           int
	Errors            int
	BotNamesFixed     int
}

func isAIMetadataOperation(msg *waProto.Message) bool {
	pm := msg.GetProtocolMessage()
	return pm != nil && pm.GetType() == waProto.ProtocolMessage_AI_METADATA_OPERATION
}

// isBotMessage reports whether evt originates from a WhatsApp bot account
// (either in a direct bot chat or sent by a bot inside a group), covering
// both @bot JIDs and legacy 1313555xxxx/131655500xx numbers.
func isBotMessage(evt *events.Message, senderJID types.JID) bool {
	if senderJID.ToNonAD().IsBot() {
		return true
	}
	if evt == nil {
		return false
	}
	return evt.Info.Sender.ToNonAD().IsBot() ||
		evt.Info.SenderAlt.ToNonAD().IsBot() ||
		evt.Info.Chat.ToNonAD().IsBot()
}

// IsBotMessage exports isBotMessage for unit tests.
func IsBotMessage(evt *events.Message, senderJID types.JID) bool {
	return isBotMessage(evt, senderJID)
}

func (h *WhatsAppEventHandler) resolveBotEventSender(evt *events.Message) types.JID {
	if evt.Info.IsFromMe {
		s := evt.Info.Sender.ToNonAD()
		if s.IsEmpty() && h.waClient != nil && h.waClient.CoreClient() != nil && h.waClient.CoreClient().Store.ID != nil {
			s = h.waClient.CoreClient().Store.ID.ToNonAD()
		}
		return s
	}
	if evt.Info.IsGroup {
		s := evt.Info.Sender.ToNonAD()
		if s.Server == types.HiddenUserServer {
			if alt := evt.Info.SenderAlt.ToNonAD(); !alt.IsEmpty() && alt.Server == types.DefaultUserServer {
				return alt
			}
			if h.msgStore != nil {
				if resolved := h.msgStore.ResolveChatID(s.String()); resolved != s.String() {
					if parsed, err := types.ParseJID(resolved); err == nil {
						return parsed
					}
				}
			}
		}
		return s
	}
	return evt.Info.Chat.ToNonAD()
}

// handleRichResponse inserts or updates a streamed/direct AIRichResponseMessage
// in place without adding entries to extra.edits or bumping unread on updates.
func (h *WhatsAppEventHandler) handleRichResponse(evt *events.Message, extraction *chatsvc.RichResponseExtraction) bool {
	if extraction == nil || extraction.Response == nil {
		return false
	}
	chatID := evt.Info.Chat.ToNonAD().String()
	if chatID == "status@broadcast" {
		return true
	}
	if h.msgStore == nil {
		return true
	}

	senderJID := h.resolveBotEventSender(evt)
	targetID := extraction.TargetID
	if targetID == "" {
		targetID = string(evt.Info.MsgBotInfo.EditTargetID)
	}
	if targetID == "" {
		targetID = evt.Info.ID
	}
	versionTS := extraction.EditedAtMs
	if versionTS <= 0 {
		versionTS = evt.Info.Timestamp.UnixMilli()
	}
	msgTS := evt.Info.Timestamp.UnixMilli()
	if msgTS <= 0 {
		msgTS = versionTS
	}

	assistant := chatmodel.BotKindFromJIDs(senderJID, evt.Info.Chat)
	parsed := chatsvc.ParseRichResponse(extraction.Response, chatsvc.ParseRichResponseOptions{
		Assistant: assistant,
		EditType:  evt.Info.MsgBotInfo.EditType,
		VersionTS: versionTS,
	})

	from := senderJID.String()
	to := "me"
	if evt.Info.IsFromMe {
		from = "me"
		to = chatID
	}
	senderName := evt.Info.PushName
	chatName := ""
	if !evt.Info.IsGroup {
		if botName := chatmodel.BotDisplayName(chatID); botName != "" {
			chatName = h.botDisplayNameOrCustom(chatID, botName)
			if !evt.Info.IsFromMe {
				senderName = chatName
			}
		} else {
			if evt.Info.IsFromMe {
				chatName, _ = h.msgStore.GetContactName(chatID)
			} else {
				chatName = senderName
			}
		}
	} else if botName := chatmodel.BotDisplayName(senderJID.String()); botName != "" {
		senderName = h.botDisplayNameOrCustom(senderJID.String(), botName)
	}

	replyToID := ""
	forwarded := evt.IsBotForwarded || evt.Message.GetBotForwardedMessage() != nil
	if ci := extraction.Response.GetContextInfo(); ci != nil {
		replyToID = ci.GetStanzaID()
		if ci.GetIsForwarded() {
			forwarded = true
		}
	}
	if !forwarded {
		if ci := whatsapp.GetContextInfo(evt.Message); ci != nil && ci.GetIsForwarded() {
			forwarded = true
		}
	}

	var rawProto []byte
	if b, err := proto.Marshal(evt.Message); err == nil {
		rawProto = b
	}

	inserted, updated, extra, err := h.msgStore.UpsertAIResponse(
		targetID, chatID, from, to, parsed.Content, senderName, chatName,
		msgTS, parsed.Meta, rawProto, replyToID, forwarded, evt.Info.IsFromMe,
	)
	if err != nil {
		fmt.Printf("[AI] Failed to upsert rich response %s: %v\n", targetID, err)
		return true
	}

	resolvedChatID := h.msgStore.ResolveChatID(chatID)
	if inserted || updated {
		// Stop synthetic typing dots before broadcasting the bubble so dots
		// and the Thinking/answer bubble never remain on screen together.
		h.stopBotTypingFor(resolvedChatID, senderJID.String())
	}
	if inserted {
		msg := &chatrepo.Message{
			ID:         targetID,
			ChatID:     chatID,
			From:       from,
			To:         to,
			Content:    parsed.Content,
			Timestamp:  msgTS,
			Status:     "received",
			Type:       "text",
			SenderName: senderName,
			ChatName:   chatName,
			ReplyToID:  replyToID,
			Forwarded:  forwarded,
			Extra:      extra,
		}
		if evt.Info.IsFromMe {
			msg.Status = "sent"
		}
		if sb, ok := h.httpServer.(interface{ BroadcastSavedMessage(*chatrepo.Message) }); ok {
			sb.BroadcastSavedMessage(msg)
		} else if h.httpServer != nil {
			payload := map[string]interface{}{
				"id":         msg.ID,
				"chatId":     resolvedChatID,
				"from":       msg.From,
				"to":         msg.To,
				"content":    msg.Content,
				"timestamp":  msg.Timestamp,
				"status":     msg.Status,
				"type":       msg.Type,
				"senderName": msg.SenderName,
				"chatName":   msg.ChatName,
				"replyToId":  msg.ReplyToID,
				"forwarded":  msg.Forwarded,
				"extra":      msg.Extra,
			}
			if bot := chatmodel.BotKind(resolvedChatID); bot != "" {
				payload["bot"] = bot
			}
			h.httpServer.BroadcastMessage("new_message", payload)
		}
		if !evt.Info.IsFromMe {
			h.unarchiveOnIncoming(chatID)
		}
	} else if updated {
		if chat, changed := h.msgStore.SyncChatPreview(targetID, parsed.Content); changed {
			h.broadcastChatEvent("chat_update", chat, map[string]interface{}{"lastMsg": parsed.Content})
		}
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("message_edited", map[string]interface{}{
				"chatId":  resolvedChatID,
				"id":      targetID,
				"content": parsed.Content,
				"extra":   extra,
			})
		}
	}

	if len(parsed.Downloads) > 0 && h.storage != nil && extra != nil && extra.AI != nil {
		// Only fetch images not yet saved locally.
		var pending []chatsvc.ParsedAIImageDownload
		for _, dl := range parsed.Downloads {
			if dl.BlockIndex < len(extra.AI.Blocks) && dl.ImageIndex < len(extra.AI.Blocks[dl.BlockIndex].Images) {
				if strings.HasPrefix(extra.AI.Blocks[dl.BlockIndex].Images[dl.ImageIndex].URL, "/media/") {
					continue
				}
			}
			pending = append(pending, dl)
		}
		if len(pending) > 0 {
			go h.downloadAIImages(targetID, resolvedChatID, pending)
		}
	}
	return true
}

func (h *WhatsAppEventHandler) botDisplayNameOrCustom(jidStr, fallback string) string {
	saved := h.customSavedContactName(jidStr)
	if h.botIdentity != nil {
		if resolved := h.botIdentity.ResolveBotName(context.Background(), jidStr, saved); resolved != "" {
			return resolved
		}
	}
	if saved != "" {
		return saved
	}
	return fallback
}

func (h *WhatsAppEventHandler) customSavedContactName(jidStr string) string {
	if h.waClient == nil || h.waClient.CoreClient() == nil || h.waClient.CoreClient().Store == nil || h.waClient.CoreClient().Store.Contacts == nil {
		return ""
	}
	parsed, err := types.ParseJID(jidStr)
	if err != nil {
		return ""
	}
	info, err := h.waClient.CoreClient().Store.Contacts.GetContact(context.Background(), parsed)
	if err != nil || !info.Found {
		return ""
	}
	if name := strings.TrimSpace(info.FullName); name != "" {
		return name
	}
	return strings.TrimSpace(info.FirstName)
}

func (h *WhatsAppEventHandler) downloadAIImages(targetID, chatID string, downloads []chatsvc.ParsedAIImageDownload) {
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			if !whatsapp.IsPublicHTTPURL(req.URL.String()) {
				return fmt.Errorf("blocked redirect to non-public URL")
			}
			return nil
		},
	}

	safeID := strings.NewReplacer("/", "_", "\\", "_", "..", "_", "@", "_").Replace(targetID)
	nowMs := time.Now().UnixMilli()
	type imageResult struct {
		dl       chatsvc.ParsedAIImageDownload
		localURL string
		failed   bool
	}
	results := make([]imageResult, 0, len(downloads))

	for _, dl := range downloads {
		if dl.ExpiresAt > 0 && nowMs > dl.ExpiresAt {
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		if !whatsapp.IsPublicHTTPURL(dl.RemoteURL) {
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, dl.RemoteURL, nil)
		if err != nil {
			cancel()
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 || (ct != "" && !strings.HasPrefix(ct, "image/")) {
			resp.Body.Close()
			cancel()
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxAIImageBytes+1))
		resp.Body.Close()
		cancel()
		if err != nil || len(data) == 0 || len(data) > maxAIImageBytes {
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		ext := aiImageExt(ct, dl.MimeType)
		filename := fmt.Sprintf("ai_img_%s_%d_%d%s", safeID, dl.BlockIndex, dl.ImageIndex, ext)
		saveCtx, saveCancel := context.WithTimeout(context.Background(), 15*time.Second)
		_, saveErr := h.storage.Save(saveCtx, filename, bytes.NewReader(data))
		saveCancel()
		if saveErr != nil {
			results = append(results, imageResult{dl: dl, failed: true})
			continue
		}
		results = append(results, imageResult{dl: dl, localURL: "/media/" + filename})
	}

	if h.msgStore == nil || len(results) == 0 {
		return
	}
	stored, err := h.msgStore.GetMessageByID(targetID)
	if err != nil || stored == nil || stored.Extra == nil || stored.Extra.AI == nil {
		return
	}
	changed := false
	for _, res := range results {
		bi, ii := res.dl.BlockIndex, res.dl.ImageIndex
		// Prefer matching by ContentHash if blocks shifted during streaming.
		matched := false
		if res.dl.ContentHash != "" {
			for bIdx := range stored.Extra.AI.Blocks {
				if stored.Extra.AI.Blocks[bIdx].Type != "images" {
					continue
				}
				for iIdx := range stored.Extra.AI.Blocks[bIdx].Images {
					img := &stored.Extra.AI.Blocks[bIdx].Images[iIdx]
					if img.ContentHash == res.dl.ContentHash {
						if res.localURL != "" && img.URL != res.localURL {
							img.URL = res.localURL
							img.Failed = false
							changed = true
						} else if res.failed && img.URL == "" && !img.Failed {
							img.Failed = true
							changed = true
						}
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
		}
		if matched {
			continue
		}
		if bi < len(stored.Extra.AI.Blocks) && stored.Extra.AI.Blocks[bi].Type == "images" && ii < len(stored.Extra.AI.Blocks[bi].Images) {
			img := &stored.Extra.AI.Blocks[bi].Images[ii]
			if res.localURL != "" && img.URL != res.localURL {
				img.URL = res.localURL
				img.Failed = false
				changed = true
			} else if res.failed && img.URL == "" && !img.Failed {
				img.Failed = true
				changed = true
			}
		}
	}
	if !changed {
		return
	}
	if err := h.msgStore.UpdateMessageExtra(targetID, stored.Extra); err != nil {
		return
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_edited", map[string]interface{}{
			"chatId":  chatID,
			"id":      targetID,
			"content": stored.Content,
			"extra":   stored.Extra,
		})
	}
}

func aiImageExt(contentType, fallbackMime string) string {
	mime := contentType
	if mime == "" {
		mime = strings.ToLower(fallbackMime)
	}
	switch {
	case strings.Contains(mime, "png"):
		return ".png"
	case strings.Contains(mime, "webp"):
		return ".webp"
	case strings.Contains(mime, "gif"):
		return ".gif"
	default:
		return ".jpg"
	}
}

// RunAIRepair runs the one-time idempotent bot/rich-response history recovery
// and ensures bot chat names ("Muse", "Meta AI") are correct on the active account.
func (h *WhatsAppEventHandler) RunAIRepair() {
	if h.msgStore == nil {
		return
	}
	if fixed, err := h.msgStore.RepairBotNames(h.customSavedContactName); err != nil {
		fmt.Printf("[AI] Bot name repair failed: %v\n", err)
	} else if fixed > 0 {
		fmt.Printf("[AI] Fixed %d bot chat/contact name(s)\n", fixed)
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "bot_names"})
		}
	}

	if h.msgStore.HasRepairRun(aiHistoryRepairName) {
		return
	}
	parseFn := func(chat types.JID, webMsg *waWeb.WebMessageInfo) (*events.Message, error) {
		if h.waClient != nil && h.waClient.CoreClient() != nil {
			return h.waClient.CoreClient().ParseWebMessage(chat, webMsg)
		}
		return parseWebMessageFallback(chat, webMsg), nil
	}
	stats, err := RepairAIHistory(h.msgStore, parseFn, h.customSavedContactName)
	if err != nil {
		fmt.Printf("[AI] History repair failed: %v\n", err)
		return
	}
	_ = h.msgStore.MarkRepairRun(aiHistoryRepairName)
	if stats.RecoveredVisible > 0 || stats.RecoveredHidden > 0 || stats.AlbumItemsAdded > 0 {
		fmt.Printf("[AI] History repair recovered visible=%d hidden=%d albums=%d albumItems=%d (scanned=%d errors=%d)\n",
			stats.RecoveredVisible, stats.RecoveredHidden, stats.AlbumsCreated, stats.AlbumItemsAdded, stats.CandidatesScanned, stats.Errors)
		if stats.RecoveredVisible > 0 && h.httpServer != nil {
			h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "ai_repair"})
		}
	}
}

// RepairAIHistory re-projects staged rows already marked imported that have no
// message row, strictly scoped to bot chats and rich-response rows elsewhere.
// It respects each chat's clear watermark (storing rows at or before the clear
// with deleted_at set), never raises unread counts, and never notifies.
func RepairAIHistory(
	store *chatrepo.MessageStore,
	parseFn func(types.JID, *waWeb.WebMessageInfo) (*events.Message, error),
	customName func(jid string) string,
) (AIHistoryRepairStats, error) {
	var stats AIHistoryRepairStats
	if store == nil {
		return stats, nil
	}
	if fixed, err := store.RepairBotNames(customName); err == nil {
		stats.BotNamesFixed = fixed
	}

	candidates, err := store.ListRepairCandidates()
	if err != nil {
		return stats, err
	}
	stats.CandidatesScanned = len(candidates)

	clearCache := map[string]int64{}
	clearAtFor := func(chatID string) int64 {
		if ts, ok := clearCache[chatID]; ok {
			return ts
		}
		ts, _ := store.ChatClearTimestamp(chatID)
		clearCache[chatID] = ts
		return ts
	}
	defaultChatName := func(chatID string) string {
		if botName := chatmodel.BotDisplayName(chatID); botName != "" {
			if customName != nil {
				if custom := strings.TrimSpace(customName(chatID)); custom != "" {
					return custom
				}
			}
			return botName
		}
		return ""
	}

	type pendingChild struct {
		chatID string
		ts     int64
		item   chatrepo.HistoryImportAlbumChild
	}
	var albumChildren []pendingChild

	for _, cand := range candidates {
		var webMsg waWeb.WebMessageInfo
		if err := proto.Unmarshal(cand.Raw, &webMsg); err != nil {
			stats.Skipped++
			continue
		}
		isBotChat := chatmodel.IsBotJID(cand.ChatID)
		hasRich := chatsvc.ExtractRichResponse(webMsg.GetMessage()) != nil
		if !isBotChat && !hasRich {
			stats.Skipped++
			continue
		}
		if isBotChat {
			stats.BotRows++
		}
		if hasRich {
			stats.RichResponses++
		}

		chatJID, err := types.ParseJID(cand.ChatID)
		if err != nil {
			stats.Errors++
			continue
		}
		var evt *events.Message
		if parseFn != nil {
			evt, err = parseFn(chatJID, &webMsg)
		} else {
			evt = parseWebMessageFallback(chatJID, &webMsg)
		}
		if err != nil || evt == nil {
			stats.Errors++
			continue
		}
		if evt.Message == nil {
			evt.Message = webMsg.GetMessage()
		}
		if evt.Info.ID == "" {
			evt.Info.ID = webMsg.GetKey().GetID()
		}

		item, err := histservice.ProjectHistoricalItem(evt, cand.ChatID)
		if err != nil || item == nil {
			stats.Skipped++
			continue
		}
		if item.AlbumChild != nil {
			ts := item.AlbumChild.Timestamp
			if ts <= 0 {
				ts = cand.Timestamp
			}
			albumChildren = append(albumChildren, pendingChild{
				chatID: cand.ChatID,
				ts:     ts,
				item:   *item.AlbumChild,
			})
			continue
		}

		msg := item.Message
		if msg.Timestamp <= 0 {
			msg.Timestamp = cand.Timestamp
		}
		clearAt := clearAtFor(cand.ChatID)
		var deletedAt int64
		if clearAt > 0 && msg.Timestamp <= clearAt {
			deletedAt = clearAt
		}
		inserted, err := store.InsertRepairedMessage(&msg, cand.Raw, deletedAt, defaultChatName(cand.ChatID))
		if err != nil {
			stats.Errors++
			continue
		}
		if inserted {
			if deletedAt > 0 {
				stats.RecoveredHidden++
			} else {
				stats.RecoveredVisible++
			}
		}
	}

	// Pass 2: fold MEDIA_ALBUM children into their parent album rows.
	for _, child := range albumChildren {
		clearAt := clearAtFor(child.chatID)
		var deletedAt int64
		if clearAt > 0 && child.ts <= clearAt {
			deletedAt = clearAt
		}
		created, attached, err := store.AttachRepairedAlbumItem(
			child.item.ParentID,
			child.item.Item,
			child.chatID,
			child.item.From,
			child.item.To,
			child.item.Status,
			child.item.SenderName,
			defaultChatName(child.chatID),
			child.ts,
			deletedAt,
		)
		if err != nil {
			stats.Errors++
			continue
		}
		if created {
			stats.AlbumsCreated++
			if deletedAt > 0 {
				stats.RecoveredHidden++
			} else {
				stats.RecoveredVisible++
			}
		}
		if attached {
			stats.AlbumItemsAdded++
		}
	}

	return stats, nil
}

func parseWebMessageFallback(chat types.JID, webMsg *waWeb.WebMessageInfo) *events.Message {
	if webMsg == nil {
		return nil
	}
	key := webMsg.GetKey()
	fromMe := key.GetFromMe()
	sender := chat.ToNonAD()
	if chat.Server == types.GroupServer && !fromMe {
		if p, err := types.ParseJID(key.GetParticipant()); err == nil && !p.IsEmpty() {
			sender = p.ToNonAD()
		}
	}
	ts := time.Unix(int64(webMsg.GetMessageTimestamp()), 0)
	if webMsg.GetMessageTimestamp() == 0 {
		ts = time.Time{}
	}
	evt := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     chat.ToNonAD(),
				Sender:   sender,
				IsFromMe: fromMe,
				IsGroup:  chat.Server == types.GroupServer,
			},
			ID:        types.MessageID(key.GetID()),
			Timestamp: ts,
			PushName:  webMsg.GetPushName(),
		},
		Message: webMsg.GetMessage(),
	}
	return evt.UnwrapRaw()
}
