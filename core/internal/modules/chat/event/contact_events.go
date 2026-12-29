package event

import (
	"context"
	"fmt"
	"go.mau.fi/whatsmeow/types"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"

	chatmodel "wa-bot/internal/modules/chat/model"
)

func (h *WhatsAppEventHandler) handlePictureChange(evt *events.Picture) {
	if h.msgStore == nil {
		return
	}
	jid := evt.JID.String()
	// Muse's photo comes from hatch metadata / A/B prop 26190, not WhatsApp profile pictures.
	if chatmodel.BotKind(jid) == chatmodel.BotMuse {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		avatar := ""
		if !evt.Remove {
			if url, err := h.waClient.GetProfilePictureInfo(ctx, jid); err == nil {
				avatar = url
			}
		}
		if err := h.msgStore.UpdateChatAvatar(jid, avatar); err == nil && h.httpServer != nil {
			payload := map[string]interface{}{
				"chatId": jid,
				"name":   "",
				"avatar": avatar,
			}
			if bot := chatmodel.BotKind(jid); bot != "" {
				payload["bot"] = bot
			}
			h.httpServer.BroadcastMessage("chat_name_update", payload)
		}
	}()
}

func (h *WhatsAppEventHandler) handlePushName(evt *events.PushName) {
	if h.msgStore == nil || strings.TrimSpace(evt.NewPushName) == "" {
		return
	}
	seen := map[string]struct{}{}
	for _, jid := range []types.JID{evt.JID.ToNonAD(), evt.JIDAlt.ToNonAD()} {
		if jid.IsEmpty() {
			continue
		}
		id := jid.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		renamed, err := h.msgStore.ApplyPushName(id, evt.OldPushName, evt.NewPushName)
		if err != nil {
			fmt.Printf("[CONTACT] Failed to apply push name for %s: %v\n", id, err)
			continue
		}
		if renamed && h.httpServer != nil {
			payload := map[string]interface{}{
				"chatId": id,
				"name":   strings.TrimSpace(evt.NewPushName),
				"avatar": "",
			}
			if bot := chatmodel.BotKind(id); bot != "" {
				payload["bot"] = bot
			}
			h.httpServer.BroadcastMessage("chat_name_update", payload)
		}
	}
}

// handleUserAbout stores a contact's updated about text.
func (h *WhatsAppEventHandler) handleUserAbout(evt *events.UserAbout) {
	if h.msgStore == nil || evt.JID.IsEmpty() {
		return
	}
	if err := h.msgStore.SaveContactAbout(evt.JID.ToNonAD().String(), evt.Status); err != nil {
		fmt.Printf("[CONTACT] Failed to save about for %s: %v\n", evt.JID, err)
	}
}

// settingUnarchiveOnMessage is the app setting mirroring WhatsApp's "Keep
// chats archived" (inverted). Unset means WhatsApp's default: unarchive.

func (h *WhatsAppEventHandler) handleContact(evt *events.Contact) {
	if h.msgStore == nil || evt == nil || evt.Action == nil {
		return
	}
	name := strings.TrimSpace(evt.Action.GetFullName())
	if name == "" {
		name = strings.TrimSpace(evt.Action.GetFirstName())
	}
	if name == "" {
		name = strings.TrimSpace(evt.Action.GetUsername())
	}
	if name == "" {
		return
	}
	jids := []types.JID{evt.JID.ToNonAD()}
	for _, raw := range []string{evt.Action.GetPnJID(), evt.Action.GetLidJID()} {
		if jid, err := types.ParseJID(raw); err == nil && !jid.IsEmpty() {
			jids = append(jids, jid.ToNonAD())
		}
	}
	seen := make(map[string]struct{}, len(jids))
	for _, jid := range jids {
		if jid.IsEmpty() {
			continue
		}
		value := jid.String()
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		if err := h.msgStore.UpdateContactName(value, name); err != nil {
			fmt.Printf("[CONTACT] Failed to save contact name for %s: %v\n", value, err)
		}
	}
}

func (h *WhatsAppEventHandler) lidToPhone(jid string) string {
	if !strings.HasSuffix(jid, "@lid") || h.waClient == nil {
		return jid
	}
	core := h.waClient.CoreClient()
	if core == nil || core.Store == nil || core.Store.LIDs == nil {
		return jid
	}
	parsed, err := types.ParseJID(jid)
	if err != nil {
		return jid
	}
	phone, err := core.Store.LIDs.GetPNForLID(context.Background(), parsed)
	if err != nil || phone.IsEmpty() {
		return jid
	}
	if h.msgStore != nil {
		_ = h.msgStore.SaveLIDMapping(parsed.ToNonAD().String(), phone.ToNonAD().String())
	}
	return phone.ToNonAD().String()
}

// handleChatPresence broadcasts incoming typing/recording indicators.
