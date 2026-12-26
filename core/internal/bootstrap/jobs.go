package bootstrap

import (
	"context"
	"time"

	statusrepo "wa-bot/internal/modules/status/repository"
	"wa-bot/internal/platform/whatsapp"
)

func startBackgroundJobs(waClient *whatsapp.WhatsAppClient, statusStore *statusrepo.Store) {
	// Purge expired statuses (stories) hourly; they live for 24h.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		statusStore.ExpireStatuses()
		for range ticker.C {
			statusStore.ExpireStatuses()
		}
	}()

	// Renew channel (newsletter) live-update subscriptions every 15 minutes.
	go func() {
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		renew := func() {
			if !waClient.IsConnected() || !waClient.IsLoggedIn() {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			channels, err := waClient.ListChannels(ctx)
			if err != nil {
				return
			}
			for _, ch := range channels {
				subCtx, subCancel := context.WithTimeout(context.Background(), 30*time.Second)
				_, _ = waClient.SubscribeChannelLive(subCtx, ch.JID)
				subCancel()
			}
		}
		renew()
		for range ticker.C {
			renew()
		}
	}()
}
