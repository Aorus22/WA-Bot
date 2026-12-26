package service

import (
	"context"
	"fmt"

	"os"
	"strings"

	"github.com/mdp/qrterminal"

	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

// SessionService drives WhatsApp login and QR pairing broadcasts.
type SessionService struct {
	waClient    *whatsapp.WhatsAppClient
	broadcaster ws.Broadcaster
}

func NewSessionService(waClient *whatsapp.WhatsAppClient, broadcaster ws.Broadcaster) *SessionService {
	return &SessionService{waClient: waClient, broadcaster: broadcaster}
}

func (s *SessionService) HandleSession() {
	if !s.waClient.IsLoggedIn() {
		qrChan, err := s.waClient.GetQRChannel(context.Background())
		if err != nil {
			fmt.Printf("failed to get QR channel: %v\n", err)
			return
		}
		if err := s.waClient.Connect(); err != nil {
			fmt.Printf("failed to connect to WhatsApp: %v\n", err)
			return
		}
		fmt.Println("Waiting for QR code scan (check frontend or terminal)...")
		for evt := range qrChan {
			if evt.Event == "code" {
				fmt.Println("\n=== SCAN QR CODE IN FRONTEND ===")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				s.broadcaster.BroadcastMessage("qr_code", map[string]string{"code": evt.Code})
			} else if evt.Event == "success" {
				fmt.Println("\n[AUTH] Successfully authenticated!")
				s.broadcaster.BroadcastMessage("auth_success", map[string]string{"phone": s.waClient.Phone()})
				break
			} else {
				fmt.Println("Login event:", evt.Event)
				if strings.HasPrefix(evt.Event, "err-") {
					s.broadcaster.BroadcastMessage("auth_error", map[string]string{"error": evt.Event})
				}
			}
		}
	} else {
		if err := s.waClient.Connect(); err != nil {
			fmt.Printf("failed to connect to WhatsApp: %v\n", err)
			return
		}
		fmt.Println("[AUTH] Successfully authenticated!")
		s.broadcaster.BroadcastMessage("auth_success", map[string]string{"phone": s.waClient.Phone()})
	}
}
