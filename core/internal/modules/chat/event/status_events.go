package event

import (
	"go.mau.fi/whatsmeow/types"
	"strings"

	"bytes"
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	statusmodel "wa-bot/internal/modules/status/model"
)

// handleStatusMessage stores an incoming status (story) update: media is
// downloaded to local storage where possible, then a status_new event is
// broadcast.
func (h *WhatsAppEventHandler) handleStatusMessage(evt *events.Message) {
	if h.msgStore == nil {
		return
	}
	sender := evt.Info.Sender.ToNonAD()
	if sender.Server != types.DefaultUserServer {
		if alt := evt.Info.SenderAlt.ToNonAD(); !alt.IsEmpty() && alt.Server == types.DefaultUserServer {
			sender = alt
		}
	}

	entry := &statusmodel.StatusEntry{
		ID:        evt.Info.ID,
		Sender:    sender.String(),
		Timestamp: evt.Info.Timestamp.UnixMilli(),
		ExpiresAt: evt.Info.Timestamp.Add(24 * time.Hour).UnixMilli(),
		Type:      "text",
	}

	msg := evt.Message
	// Statuses may be wrapped (view-once style); unwrap for rendering.
	if inner := msg.GetViewOnceMessageV2().GetMessage(); inner != nil {
		msg = inner
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch {
	case msg.GetExtendedTextMessage() != nil:
		entry.Content = msg.GetExtendedTextMessage().GetText()
	case msg.GetConversation() != "":
		entry.Content = msg.GetConversation()
	case msg.GetImageMessage() != nil:
		entry.Type = "image"
		entry.Content = msg.GetImageMessage().GetCaption()
		data, err := h.waClient.CoreClient().Download(ctx, msg.GetImageMessage())
		if err == nil && len(data) > 0 {
			filename := fmt.Sprintf("status_%d_%s.jpg", time.Now().UnixMilli(), strings.ReplaceAll(sender.String(), "@", "_"))
			if _, serr := h.storage.Save(ctx, filename, bytes.NewReader(data)); serr == nil {
				entry.MediaURL = "/media/" + filename
			}
		}
	case msg.GetVideoMessage() != nil:
		entry.Type = "video"
		entry.Content = msg.GetVideoMessage().GetCaption()
	case msg.GetAudioMessage() != nil:
		entry.Type = "audio"
	}
	if entry.Type == "text" && strings.TrimSpace(entry.Content) == "" {
		return // unsupported/empty status
	}

	if raw, err := proto.Marshal(evt.Message); err == nil {
		h.statusStore.SaveStatus(entry, raw)
	} else {
		h.statusStore.SaveStatus(entry, nil)
	}

	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("status_new", map[string]interface{}{
			"sender": h.msgStore.ResolveChatID(entry.Sender),
			"id":     entry.ID,
		})
	}
	fmt.Printf("[STATUS] Stored %s from %s (type=%s)", entry.ID, entry.Sender, entry.Type)
}

// handleChannelMessage broadcasts an incoming channel post to clients.
