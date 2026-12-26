package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

// Handler exposes WhatsApp channels (newsletters): follow/unfollow,
// message feed, reactions, and mute.
type Handler struct {
	client      *whatsapp.WhatsAppClient
	broadcaster ws.Broadcaster
}

func NewHandler(client *whatsapp.WhatsAppClient, broadcaster ws.Broadcaster) *Handler {
	return &Handler{client: client, broadcaster: broadcaster}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	channels, err := h.client.ListChannels(ctx)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if channels == nil {
		channels = []*whatsapp.ChannelInfo{}
	}
	httpx.WriteJSON(w, channels)
}

func (h *Handler) Preview(w http.ResponseWriter, r *http.Request) {
	link := r.URL.Query().Get("url")
	if link == "" {
		httpx.WriteError(w, http.StatusBadRequest, "url query parameter is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	info, err := h.client.PreviewChannel(ctx, link)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteJSON(w, info)
}

func (h *Handler) Follow(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		httpx.WriteError(w, http.StatusBadRequest, "url is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	info, err := h.client.FollowChannel(ctx, req.URL)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if h.broadcaster != nil {
		h.broadcaster.BroadcastMessage("channels_changed", map[string]string{"reason": "followed"})
	}
	httpx.WriteSuccess(w, map[string]interface{}{"channel": info})
}

func (h *Handler) Unfollow(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	channelID := mux.Vars(r)["id"]
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := h.client.UnfollowChannel(ctx, channelID); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if h.broadcaster != nil {
		h.broadcaster.BroadcastMessage("channels_changed", map[string]string{"reason": "unfollowed"})
	}
	httpx.WriteSuccess(w, nil)
}

func (h *Handler) Mute(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	channelID := mux.Vars(r)["id"]
	var req struct {
		Muted bool `json:"muted"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := h.client.SetChannelMuted(ctx, channelID, req.Muted); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}

func (h *Handler) Messages(w http.ResponseWriter, r *http.Request) {
	channelID := mux.Vars(r)["id"]
	count := 30
	if c := r.URL.Query().Get("count"); c != "" {
		if parsed, err := strconv.Atoi(c); err == nil && parsed > 0 {
			count = parsed
		}
	}
	var before int64
	if b := r.URL.Query().Get("before"); b != "" {
		before, _ = strconv.ParseInt(b, 10, 64)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	msgs, _, err := h.client.GetChannelMessages(ctx, channelID, count, before)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if msgs == nil {
		msgs = []*whatsapp.ChannelMessage{}
	}
	httpx.WriteJSON(w, msgs)
}

func (h *Handler) React(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	vars := mux.Vars(r)
	channelID := vars["id"]
	var req struct {
		Emoji     string `json:"emoji"`
		MessageID string `json:"messageId"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	serverID, _ := strconv.ParseInt(vars["serverId"], 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := h.client.ReactChannelMessage(ctx, channelID, serverID, req.MessageID, req.Emoji); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}
