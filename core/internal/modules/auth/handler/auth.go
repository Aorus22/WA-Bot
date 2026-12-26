package handler

import (
	"net/http"

	"wa-bot/internal/platform/httpx"
	"wa-bot/internal/platform/whatsapp"
)

// AccountController owns the logout -> new QR flow and per-account data.
type AccountController interface {
	Logout() error
}

// QRCodeProvider returns the latest unpaired QR code string.
type QRCodeProvider interface {
	LatestQRCode() string
}

type Handler struct {
	client   *whatsapp.WhatsAppClient
	accounts AccountController
	qr       QRCodeProvider
}

func NewHandler(client *whatsapp.WhatsAppClient, accounts AccountController, qr QRCodeProvider) *Handler {
	return &Handler{client: client, accounts: accounts, qr: qr}
}
func (sh *Handler) QRCode(w http.ResponseWriter, r *http.Request) {
	var code string
	if sh.qr != nil {
		code = sh.qr.LatestQRCode()
	}
	httpx.WriteJSON(w, map[string]string{"code": code})
}

func (sh *Handler) GetStatus(w http.ResponseWriter, r *http.Request) {
	isLoggedIn := sh.client != nil && sh.client.IsLoggedIn()
	phone := ""
	if isLoggedIn {
		phone = sh.client.Phone()
	}
	httpx.WriteJSON(w, map[string]interface{}{
		"isLoggedIn": isLoggedIn,
		"phone":      phone,
	})
}

func (sh *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if sh.client == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "WhatsApp client not initialized")
		return
	}
	var err error
	if sh.accounts != nil {
		err = sh.accounts.Logout()
	} else {
		err = sh.client.Logout()
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteSuccess(w, nil)
}
