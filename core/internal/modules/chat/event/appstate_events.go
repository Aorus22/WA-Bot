package event

import (
	chatrepo "wa-bot/internal/modules/chat/repository"
	histservice "wa-bot/internal/modules/history/service"

	"bytes"
	"context"
	"errors"
	"fmt"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// handleAppState follows app-state changes that have no typed event. Right now
// that is the stickers starred in WhatsApp, which the picker shows as "Starred".
func (h *WhatsAppEventHandler) handleAppState(evt *events.AppState) {
	if h.msgStore == nil || evt == nil || len(evt.Index) < 2 || evt.Index[0] != appstate.IndexFavoriteSticker {
		return
	}
	action := evt.SyncActionValue.GetStickerAction()
	if action == nil {
		return
	}
	id := evt.Index[1]
	if !action.GetIsFavorite() {
		if err := h.msgStore.DeleteFavoriteSticker(id); err != nil {
			fmt.Printf("[STICKER] Failed to remove starred sticker %s: %v\n", id, err)
		}
		return
	}
	go h.saveStarredSticker(id, action)
}

func (h *WhatsAppEventHandler) saveStarredSticker(id string, action *waSyncAction.StickerAction) {
	if h.storage == nil || h.waClient == nil || h.waClient.CoreClient() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The sync action carries no plain-file hash, so the download cannot be
	// verified against one; the MAC check on the encrypted file still runs.
	data, err := h.waClient.CoreClient().DownloadMediaWithPath(ctx, action.GetDirectPath(),
		action.GetFileEncSHA256(), nil, action.GetMediaKey(), whatsmeow.MediaImage, "", true)
	if err != nil && !errors.Is(err, whatsmeow.ErrInvalidMediaSHA256) {
		fmt.Printf("[STICKER] Failed to download starred sticker %s: %v\n", id, err)
		return
	}
	if len(data) == 0 {
		return
	}
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id)
	filename := fmt.Sprintf("wa_sticker_%s.webp", safe)
	if _, err := h.storage.Save(ctx, filename, bytes.NewReader(data)); err != nil {
		fmt.Printf("[STICKER] Failed to store starred sticker %s: %v\n", id, err)
		return
	}
	if err := h.msgStore.SaveStarredSticker(id, "/media/"+filename, action.GetIsLottie()); err != nil {
		fmt.Printf("[STICKER] Failed to save starred sticker %s: %v\n", id, err)
	}
}

// repairLiveMediaSources makes media received live before descriptors were
// kept downloadable again: their original proto is still stored, which is all
// the on-demand download needs.
func (h *WhatsAppEventHandler) repairLiveMediaSources() {
	rows, err := h.msgStore.LiveMediaWithoutSource()
	if err != nil {
		fmt.Printf("[MEDIA] Media repair skipped: %v\n", err)
		return
	}
	fixed := 0
	for _, row := range rows {
		var msg waProto.Message
		if proto.Unmarshal(row.Proto, &msg) != nil {
			continue
		}
		chat, err := types.ParseJID(row.ChatID)
		if err != nil {
			continue
		}
		fromMe := row.SenderID == "me"
		var sender types.JID
		if !fromMe {
			sender, _ = types.ParseJID(row.SenderID)
		}
		raw, err := histservice.MediaDescriptor(chat, sender, fromMe, row.ID, time.UnixMilli(row.Timestamp), &msg)
		if err != nil {
			continue
		}
		if h.msgStore.SetMediaSource(row.ID, raw, histservice.OnDemandMediaURL(row.ChatID, row.ID)) == nil {
			fixed++
		}
		h.restoreVideoThumbnail(row.ID, msg.GetVideoMessage())
	}
	if fixed > 0 {
		fmt.Printf("[MEDIA] %d received media file(s) can be downloaded again\n", fixed)
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("chats_changed", map[string]interface{}{})
		}
	}
}

// restoreVideoThumbnail stores the preview picture that came inside a video
// message, for videos received before it was kept.
func (h *WhatsAppEventHandler) restoreVideoThumbnail(messageID string, video *waProto.VideoMessage) {
	thumb := video.GetJPEGThumbnail()
	if len(thumb) == 0 || h.storage == nil {
		return
	}
	stored, err := h.msgStore.GetMessageByID(messageID)
	if err != nil {
		return
	}
	extra := stored.Extra
	if extra == nil {
		extra = &chatrepo.MessageExtra{}
	}
	if extra.Thumbnail != "" {
		return
	}
	name := fmt.Sprintf("vidthumb_%s.jpg", messageID)
	if _, err := h.storage.Save(context.Background(), name, bytes.NewReader(thumb)); err != nil {
		return
	}
	extra.Thumbnail = "/media/" + name
	_ = h.msgStore.UpdateMessageExtra(messageID, extra)
}
