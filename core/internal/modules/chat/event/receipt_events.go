package event

import (
	"context"

	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodel "wa-bot/internal/modules/group/model"
)

func (h *WhatsAppEventHandler) handleReceipt(evt *events.Receipt) {
	// A read receipt from our own account means we read the chat on another
	// device: "read-self" when read receipts are off in privacy settings,
	// otherwise a plain "read" sent by our own JID. Clear the chat's unread
	// badge; the messages are incoming, so there is no tick to update.
	if evt.IsFromMe && (evt.Type == events.ReceiptTypeRead || evt.Type == events.ReceiptTypeReadSelf) {
		fmt.Printf("[READ_SYNC] %s read on another device (%d msgs)\n", evt.Chat, len(evt.MessageIDs))
		h.clearChatUnread(evt.Chat.ToNonAD().String(), true)
		return
	}

	if evt.Type != events.ReceiptTypeDelivered && evt.Type != events.ReceiptTypeRead {
		return
	}

	// In a group each member reports on their own, so the tick follows the
	// whole group: grey double once everyone has the message, blue once
	// everyone has read it. The per-member times back the message info sheet.
	if h.msgStore != nil && evt.IsGroup {
		h.handleGroupReceipt(evt)
		return
	}
	// A private chat has a single recipient.
	if h.msgStore == nil || evt.IsFromMe {
		return
	}
	kind := chatrepo.ReceiptDelivered
	if evt.Type == events.ReceiptTypeRead {
		kind = chatrepo.ReceiptRead
	}
	contact := evt.Chat.ToNonAD().String()
	for _, msgID := range evt.MessageIDs {
		h.applyReceipt(string(msgID), contact, kind, evt.Timestamp.UnixMilli(), nil, 1)
	}
}

// applyReceipt hands one receipt to the store, which derives the message's tick
// from all receipts so far, and tells clients when that tick moved.
func (h *WhatsAppEventHandler) applyReceipt(msgID, who string, kind chatrepo.ReceiptKind, at int64, own map[string]bool, total int) {
	status, changed, err := h.msgStore.RecordReceipt(msgID, who, kind, at, own, total)
	if err != nil {
		fmt.Printf("[RECEIPT] Failed to record receipt for %s: %v\n", msgID, err)
		return
	}
	if changed && h.httpServer != nil {
		h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": msgID, "status": status})
		fmt.Printf("✅ Updated status for %s to %s\n", msgID, status)
	}
}

// handleGroupReceipt records one member's delivery or read receipt and moves
// the message's tick forward when the whole group has caught up.
func (h *WhatsAppEventHandler) handleGroupReceipt(evt *events.Receipt) {
	kind := chatrepo.ReceiptDelivered
	if evt.Type == events.ReceiptTypeRead {
		kind = chatrepo.ReceiptRead
	}
	member := evt.Sender.ToNonAD()
	if member.Server == "lid" {
		alt := evt.SenderAlt.ToNonAD()
		if alt.Server == "s.whatsapp.net" {
			member = alt
		} else if resolved := h.msgStore.ResolveChatID(member.String()); resolved != member.String() {
			if parsed, err := types.ParseJID(resolved); err == nil {
				member = parsed
			}
		}
	}
	own := h.ownUsers()
	if own[member.User] {
		return
	}

	total := h.groupRecipientCount(evt.Chat.String(), own)
	for _, msgID := range evt.MessageIDs {
		h.applyReceipt(string(msgID), member.String(), kind, evt.Timestamp.UnixMilli(), own, total)
	}
}

// groupStatusFor is the tick a group message deserves given who has it: sent
// until every member has it, delivered until every member has read it.
// GroupStatusFor maps per-recipient delivery/read counts to the group message status.
func GroupStatusFor(delivered, read, total int) string { return groupStatusFor(delivered, read, total) }

func groupStatusFor(delivered, read, total int) string {
	return chatrepo.TickFor(delivered, read, total)
}

// repairGroupStatuses lowers group message ticks that an older build set as
// soon as a single member reported in. Only messages that have receipts are
// judged, and only against an already cached member list.
func (h *WhatsAppEventHandler) repairGroupStatuses() {
	if h.msgStore == nil {
		return
	}
	h.RunAIRepair()
	h.repairLiveMediaSources()
	fmt.Println("[RECEIPT] Checking stored ticks")
	ids, perr := h.msgStore.RepairPrivateReadStatuses()
	if perr != nil {
		fmt.Printf("[RECEIPT] Private tick repair failed: %v\n", perr)
	}
	if perr == nil && len(ids) > 0 {
		for _, id := range ids {
			if h.httpServer != nil {
				h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": id, "status": "read"})
			}
		}
		fmt.Printf("[RECEIPT] Corrected %d private message tick(s) to read\n", len(ids))
	}
	rows, err := h.msgStore.GroupMessagesWithReceipts()
	if err != nil {
		fmt.Printf("[RECEIPT] Repair skipped: %v\n", err)
		return
	}
	own := h.ownUsers()
	totals := map[string]int{}
	fixed := 0
	for _, row := range rows {
		if row.Status != "delivered" && row.Status != "read" {
			continue
		}
		total, ok := totals[row.ChatID]
		if !ok {
			if group, err := h.groupStore.GetGroupCache(row.ChatID); err == nil && group != nil {
				total = recipientCount(group, own)
			}
			totals[row.ChatID] = total
		}
		if total == 0 {
			continue
		}
		delivered, read, err := h.msgStore.CountReceipts(row.ChatID, row.ID, own)
		if err != nil {
			continue
		}
		want := groupStatusFor(delivered, read, total)
		if want == row.Status || (want == "read" && row.Status == "delivered") {
			continue
		}
		if err := h.msgStore.UpdateMessageStatus(row.ID, want); err != nil {
			continue
		}
		fixed++
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("message_status", map[string]interface{}{"id": row.ID, "status": want})
		}
	}
	if fixed > 0 {
		fmt.Printf("[RECEIPT] Corrected %d group message tick(s)\n", fixed)
	}
}

// recipientCount is how many members of the group are not us.
func recipientCount(group *groupmodel.GroupCache, own map[string]bool) int {
	count := 0
	for _, p := range group.Participants {
		user := p.JID
		if i := strings.IndexByte(user, '@'); i >= 0 {
			user = user[:i]
		}
		if !own[user] {
			count++
		}
	}
	return count
}

// ownUsers returns the user parts of our phone-number and LID identities.
func (h *WhatsAppEventHandler) ownUsers() map[string]bool {
	users := map[string]bool{}
	if h.waClient == nil || h.waClient.CoreClient() == nil || h.waClient.CoreClient().Store == nil {
		return users
	}
	store := h.waClient.CoreClient().Store
	if store.ID != nil {
		users[store.ID.User] = true
	}
	if !store.LID.IsEmpty() {
		users[store.LID.User] = true
	}
	return users
}

// groupRecipientCount is how many members besides us a group message goes to.
func (h *WhatsAppEventHandler) groupRecipientCount(chatID string, own map[string]bool) int {
	group, err := h.groupStore.GetGroupCache(chatID)
	if err != nil || group == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if h.waClient == nil {
			return 0
		}
		group = h.refreshGroupCache(ctx, chatID)
		if group == nil {
			return 0
		}
	}
	return recipientCount(group, own)
}
