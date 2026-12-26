package event

import (
	"wa-bot/internal/platform/whatsapp"

	"context"
	"fmt"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

)

// groupSync runs the full read of the joined groups once per linked account.
// GroupSync tracks one-shot startup group synchronization with retry backoff.
type GroupSync = groupSync

func (g *groupSync) Start(now time.Time) bool { return g.start(now) }
func (g *groupSync) RetryAt(t time.Time)      { g.retryAt(t) }
func (g *groupSync) Reset()                   { g.reset() }

type groupSync struct {
	mu   sync.Mutex
	done bool
	next time.Time // earliest retry after a failure
}

func (g *groupSync) start(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done || now.Before(g.next) {
		return false
	}
	g.done = true
	return true
}

func (g *groupSync) retryAt(t time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.done, g.next = false, t
}

func (g *groupSync) reset() { g.retryAt(time.Time{}) }

// syncJoinedGroups caches all joined groups once the account is online, so
// communities are known without waiting for a change in each group.
func (h *WhatsAppEventHandler) syncJoinedGroups() {
	if h.waClient == nil || h.waClient.CoreClient() == nil || !h.waClient.CoreClient().IsLoggedIn() {
		return
	}
	if !h.groupSync.start(time.Now()) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		groups, err := h.waClient.GetJoinedGroupCaches(ctx)
		if err == nil {
			err = h.communityStore.SaveJoinedGroups(groups)
		}
		if err != nil {
			fmt.Printf("[GROUP] Failed to sync joined groups: %v\n", err)
			h.groupSync.retryAt(time.Now().Add(time.Minute))
			return
		}
		h.communitiesChanged()
	}()
}

func (h *WhatsAppEventHandler) communitiesChanged() {
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "communities_changed"})
	}
}

// applyGroupMembership handles a group this account is no longer in: it was
// deleted, or we left or were removed. It reports whether that was the case.
func (h *WhatsAppEventHandler) applyGroupMembership(evt *events.GroupInfo) bool {
	chatID := evt.JID.String()
	gone := evt.Delete != nil
	if gone && h.groupStore.GetGroupKind(chatID).IsCommunity {
		h.logGroupError(chatID, h.communityStore.RemoveCommunity(chatID))
		h.communitiesChanged()
		return true
	}
	if !gone {
		own := h.ownUsers()
		for _, jid := range evt.Leave {
			gone = gone || own[jid.User]
		}
	}
	if !gone {
		return false
	}
	h.logGroupError(chatID, h.groupStore.MarkGroupLeft(chatID))
	h.communitiesChanged()
	return true
}

// applyCommunityLink stores a group being linked to or unlinked from a
// community. It returns the other group the event is about, if any.
func (h *WhatsAppEventHandler) applyCommunityLink(evt *events.GroupInfo) string {
	change := evt.Link
	if change == nil {
		change = evt.Unlink
	}
	if change == nil || change.Group.JID.IsEmpty() {
		return ""
	}
	group, community := evt.JID.String(), change.Group.JID.String()
	switch change.Type {
	case types.GroupLinkChangeTypeParent:
	case types.GroupLinkChangeTypeSub:
		group, community = community, group
	default:
		// A sibling joined or left the community; both groups are told
		// about their own link separately.
		return ""
	}
	if evt.Unlink != nil {
		if change.UnlinkReason == types.GroupUnlinkReasonDelete {
			h.logGroupError(community, h.communityStore.RemoveCommunity(community))
			return group
		}
		community = ""
	}
	h.logGroupError(group, h.communityStore.SetGroupCommunity(group, community))
	return change.Group.JID.String()
}

func (h *WhatsAppEventHandler) logGroupError(jid string, err error) {
	if err != nil {
		fmt.Printf("[GROUP] Failed to update %s: %v\n", jid, err)
	}
}

// handleAnnouncementReaction opens a reaction from an announcement group,
// where they are encrypted, and stores it like any other reaction.
func (h *WhatsAppEventHandler) handleAnnouncementReaction(evt *events.Message) {
	if h.waClient == nil {
		return
	}
	reaction, err := h.waClient.CoreClient().DecryptReaction(context.Background(), evt)
	if err != nil {
		fmt.Printf("[REACTION] Failed to decrypt %s: %v\n", evt.Info.ID, err)
		return
	}
	reaction.Key = evt.Message.GetEncReactionMessage().GetTargetMessageKey()
	h.handleReaction(evt, reaction)
}

// openComment replaces an encrypted announcement comment with its content, as
// a reply to the post it belongs to. It reports whether that worked.
func (h *WhatsAppEventHandler) openComment(evt *events.Message) bool {
	if h.waClient == nil {
		return false
	}
	comment, err := h.waClient.CoreClient().DecryptComment(context.Background(), evt)
	if err != nil {
		fmt.Printf("[COMMENT] Failed to decrypt %s: %v\n", evt.Info.ID, err)
		return false
	}
	key := evt.Message.GetEncCommentMessage().GetTargetMessageKey()
	whatsapp.SetReplyContext(comment, key.GetID(), key.GetParticipant())
	evt.Message = comment
	return true
}
