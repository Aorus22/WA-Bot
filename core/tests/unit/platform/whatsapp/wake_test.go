package whatsapp_test

import (
	"wa-bot/internal/platform/whatsapp"
	"context"
	"errors"
	"testing"
	"time"
)

func TestWakeRetry(t *testing.T) {
	for _, cancelEarly := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		calls := 0
		whatsapp.RetryWakeConnect(ctx, func(context.Context) error {
			calls++
			if calls == 3 {
				return nil
			}
			if cancelEarly {
				cancel()
			}
			return errors.New("offline")
		}, time.Millisecond)
		cancel()
		if cancelEarly && calls != 1 || !cancelEarly && calls != 3 {
			t.Fatalf("cancel=%v calls=%d", cancelEarly, calls)
		}
	}
}
