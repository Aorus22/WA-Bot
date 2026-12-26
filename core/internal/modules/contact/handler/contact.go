package handler

import (
	"net/http"

	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	"wa-bot/internal/platform/httpx"
)

type Handler struct {
	repo  *chatrepo.MessageStore
	names *chatsvc.NameService
}

func NewHandler(repo *chatrepo.MessageStore, names *chatsvc.NameService) *Handler {
	return &Handler{repo: repo, names: names}
}

func (h *Handler) GetContacts(w http.ResponseWriter, r *http.Request) {
	if h.repo == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}
	contacts, err := h.repo.GetContacts()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.names != nil {
		h.names.ApplyContactNames(contacts)
	}
	httpx.WriteJSON(w, contacts)
}
