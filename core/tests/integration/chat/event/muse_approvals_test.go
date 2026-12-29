package event_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	waTypes "go.mau.fi/whatsmeow/types"

	chatevent "wa-bot/internal/modules/chat/event"
	chathandler "wa-bot/internal/modules/chat/handler"
	chatmodel "wa-bot/internal/modules/chat/model"
	"wa-bot/internal/platform/whatsapp"
)

type approvalSendRecord struct {
	data      []byte
	requestID string
}

func makeApprovalHarness(t *testing.T, opts ...func(*chatevent.MuseApprovalOptions)) (
	*chatevent.WhatsAppEventHandler,
	*chatevent.MuseMetadataController,
	*chatevent.MuseApprovalManager,
	*[]approvalSendRecord,
	*sync.Mutex,
	*[]chatmodel.BotApproval,
	*int,
) {
	t.Helper()
	var mu sync.Mutex
	var sends []approvalSendRecord
	var emitted []chatmodel.BotApproval
	snapshots := 0

	ctrl := chatevent.NewMuseMetadataController(chatevent.MuseBootstrapOptions{
		HasMuseChat: func() bool { return true },
		SendBootstrap: func(_ context.Context, data []byte, reqID string, _ int64) error {
			mu.Lock()
			snapshots++
			sends = append(sends, approvalSendRecord{data: data, requestID: reqID})
			mu.Unlock()
			return nil
		},
	})
	aopts := chatevent.MuseApprovalOptions{
		DecideTimeout:      120 * time.Millisecond,
		SentSettleDelay:    80 * time.Millisecond,
		SettledRemoveDelay: 60 * time.Millisecond,
		ExpiredRemoveDelay: 90 * time.Millisecond,
		Emit: func(a chatmodel.BotApproval, _ bool) {
			mu.Lock()
			emitted = append(emitted, a)
			mu.Unlock()
		},
		SendDecide: func(_ context.Context, data []byte, reqID string, _ int64) error {
			mu.Lock()
			sends = append(sends, approvalSendRecord{data: data, requestID: reqID})
			mu.Unlock()
			return nil
		},
		RegisterPending: ctrl.RegisterPending,
		CancelPending:   ctrl.CancelPending,
		RefreshSnapshot: func(ctx context.Context) {
			ctrl.ForceBootstrapForSnapshot(ctx)
		},
	}
	for _, fn := range opts {
		fn(&aopts)
	}
	mgr := chatevent.NewMuseApprovalManager(aopts)
	t.Cleanup(mgr.Shutdown)

	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMuseMetadataController(ctrl)
	h.SetMuseApprovalManager(mgr)
	return h, ctrl, mgr, &sends, &mu, &emitted, &snapshots
}

func approvalEventJSON(recordJSON string) string {
	return `{"version":1,"type":"event","payload":{"event":"hitl.approval_record","seq":1,"ts_ms":1000,"payload":` + recordJSON + `}}`
}

func TestApprovalRejectsWrongSender(t *testing.T) {
	h, _, mgr, _, _, _, _ := makeApprovalHarness(t)
	contact := waTypes.NewJID("628111222333", waTypes.DefaultUserServer)
	rec := `{"record":{"approval_id":"ap-spoof","decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"connector"},"display":{"card_title":"Secret?"}}}`
	h.HandleEvent(makeHatchEventFrom(contact, contact, false, false, time.Now(), approvalEventJSON(rec), ""))
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("wrong sender approval must be rejected, got %d", len(got))
	}
}

func TestApprovalPendingTerminalExpiredAndReplayed(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	h, _, mgr, _, _, _, _ := makeApprovalHarness(t, func(o *chatevent.MuseApprovalOptions) {
		o.Now = func() time.Time { return now }
	})

	// Pending with valid options sorted allow_once, allow_always, deny.
	pending := `{"lifecycle":"pending","record":{"approval_id":"ap-1","editable_message_available":true,"message_revision":2,"decision_options":[{"kind":"deny","label_text":"Deny"},{"kind":"allow_always","label_text":"Always","label":{"scope":"host"}},{"kind":"allow_once","label_text":"Once"}],"payload":{"type":"connector","connector_payload":{"host":"api.example","method":"GET","payload_preview":"{}"}},"display":{"card_title":"Call API","request_preview_document":{"version":1,"blocks":[{"type":"text","text":"Details"},{"type":"text","key":"approval.footer","text":"Footer note"}]}}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(pending), ""))
	list := mgr.List()
	if len(list) != 1 {
		t.Fatalf("expected 1 approval, got %d", len(list))
	}
	a := list[0]
	if a.Options[0].Kind != "allow_once" || a.Options[1].Kind != "allow_always" || a.Options[1].AlwaysScope != "host" || a.Options[2].Kind != "deny" {
		t.Fatalf("unexpected option order/scope: %+v", a.Options)
	}
	if a.PayloadPreview != "" {
		t.Fatalf("empty {} payload_preview must be ignored, got %q", a.PayloadPreview)
	}
	if a.Footer != "Footer note" || len(a.PreviewBlocks) != 1 {
		t.Fatalf("expected approval.footer extracted, got footer=%q blocks=%+v", a.Footer, a.PreviewBlocks)
	}

	// Terminal settles approval, shows outcome briefly, then auto-removes; replay of old pending record is ignored.
	term := `{"lifecycle":"decided","record":{"approval_id":"ap-1","decision":"allow_once","display":{"outcome_label":"Approved once"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(term), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "settled" || got[0].OutcomeLabel != "Approved once" {
		t.Fatalf("expected settled card kept briefly with outcome label, got %+v", got)
	}
	time.Sleep(100 * time.Millisecond)
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("expected settled approval auto-removed after delay, got %d", len(got))
	}
	h.HandleEvent(makeHatchEvent(approvalEventJSON(pending), ""))
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("replayed pending record must not resurrect settled approval, got %d", len(got))
	}

	// Already expired record shows expired state, rejects decide, still accepts a late terminal record, and auto-removes.
	expMs := now.Add(-time.Second).UnixMilli()
	expRec := `{"record":{"approval_id":"ap-exp","request_expires_at_ms":` + string(int64ToBytes(expMs)) + `,"decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"network"},"display":{"card_title":"Expired?"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(expRec), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "expired" {
		t.Fatalf("expected expired state, got %+v", got)
	}
	if _, err := mgr.Decide(context.Background(), "ap-exp", chatmodel.ApprovalDecisionRequest{Decision: "allow_once"}); !errors.Is(err, chatevent.ErrApprovalExpired) {
		t.Fatalf("expected ErrApprovalExpired, got %v", err)
	}
	// Late terminal record settles the expired card before expired removal fires.
	h.HandleEvent(makeHatchEvent(approvalEventJSON(`{"lifecycle":"decided","record":{"approval_id":"ap-exp","decision":"deny","display":{"outcome_label":"Expired & closed"}}}`), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "settled" || got[0].OutcomeLabel != "Expired & closed" {
		t.Fatalf("expected late terminal to settle expired card, got %+v", got)
	}
	time.Sleep(100 * time.Millisecond)
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("expected settled-after-expiry card removed, got %+v", got)
	}

	// Expired record with no terminal record auto-removes after ExpiredRemoveDelay.
	expRec2 := `{"record":{"approval_id":"ap-exp-auto","request_expires_at_ms":` + string(int64ToBytes(expMs)) + `,"decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"network"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(expRec2), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "expired" {
		t.Fatalf("expected ap-exp-auto expired, got %+v", got)
	}
	time.Sleep(130 * time.Millisecond)
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("expected ap-exp-auto auto-removed after expired delay, got %+v", got)
	}
}

func TestApprovalDenyOnlyCases(t *testing.T) {
	opts := `[{"kind":"allow_once","label_text":"Allow"},{"kind":"deny","label_text":"Deny"}]`
	cases := []struct {
		name   string
		record string
	}{
		{"purchase_preapproval", `{"approval_id":"d1","decision_options":` + opts + `,"payload":{"type":"purchase_preapproval"}}`},
		{"stripe_checkout", `{"approval_id":"d2","decision_options":` + opts + `,"payload":{"type":"stripe_link_checkout"}}`},
		{"car_rental_reservation", `{"approval_id":"d3","decision_options":` + opts + `,"payload":{"type":"car_rental_reservation"}}`},
		{"purchase_confirmation", `{"approval_id":"d4","decision_options":` + opts + `,"payload":{"type":"purchase_confirmation"}}`},
		{"connector_checkout_payload", `{"approval_id":"d5","decision_options":` + opts + `,"payload":{"type":"connector","connector_checkout_payload":{"x":1}}}`},
		{"payment_revision", `{"approval_id":"d6","payment_revision":1,"decision_options":` + opts + `,"payload":{"type":"connector"}}`},
		{"checkout_provider", `{"approval_id":"d7","checkout_provider":"stripe","decision_options":` + opts + `,"payload":{"type":"connector"}}`},
		{"payment_selection_in_payload", `{"approval_id":"d8","decision_options":` + opts + `,"payload":{"type":"connector","connector_payload":{"payment_selection":{"id":"1"}}}}`},
		{"display_payment_setup", `{"approval_id":"d9","decision_options":` + opts + `,"payload":{"type":"connector"},"display":{"payment_setup":{"x":1}}}`},
		{"credential_required", `{"approval_id":"d10","decision_options":` + opts + `,"payload":{"type":"connector","connector_payload":{"credential_selection_required":true}}}`},
		{"credential_optional", `{"approval_id":"d11","decision_options":` + opts + `,"payload":{"type":"connector","credential_selection_optional":true}}`},
		{"browser_task_confirmation", `{"approval_id":"d12","decision_options":` + opts + `,"payload":{"type":"browser_task_confirmation"}}`},
		{"unknown_type", `{"approval_id":"d13","decision_options":` + opts + `,"payload":{"type":"mystery_action"}}`},
		{"rich_outside_safe", `{"approval_id":"d14","decision_options":` + opts + `,"payload":{"type":"browser_checkout"},"display":{"presentation_kind":"rich"}}`},
		{"outgoing_media", `{"approval_id":"d15","decision_options":` + opts + `,"payload":{"type":"outgoing_media"}}`},
		{"truncated_preview_no_fallback", `{"approval_id":"d16","decision_options":` + opts + `,"payload":{"type":"connector"},"display":{"request_preview_document":{"version":1,"truncated":true,"blocks":[{"type":"text","text":"part"}]}}}`},
		{"bad_preview_version", `{"approval_id":"d17","decision_options":` + opts + `,"payload":{"type":"connector"},"display":{"request_preview_document":{"version":9,"blocks":[]}}}`},
	}

	_, _, mgr, _, _, _, _ := makeApprovalHarness(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mgr.ApplyRecord(json.RawMessage(tc.record), waTypes.MuseJID.String())
			var found *chatmodel.BotApproval
			for _, a := range mgr.List() {
				if strings.HasPrefix(tc.record, `{"approval_id":"`+a.ID+`"`) {
					cp := a
					found = &cp
					break
				}
			}
			if found == nil {
				t.Fatalf("expected deny-only card to remain visible")
			}
			if !found.DenyOnly {
				t.Fatalf("expected denyOnly=true for %s", tc.name)
			}
			if len(found.Options) != 1 || found.Options[0].Kind != "deny" {
				t.Fatalf("expected only deny option offered for %s, got %+v", tc.name, found.Options)
			}
			// Attempting allow must be rejected.
			if _, err := mgr.Decide(context.Background(), found.ID, chatmodel.ApprovalDecisionRequest{Decision: "allow_once"}); !errors.Is(err, chatevent.ErrApprovalOptionDenied) {
				t.Fatalf("allow on deny-only must fail with ErrApprovalOptionDenied, got %v", err)
			}
		})
	}

	// Deny-only with NO deny option is still shown with zero buttons.
	mgr.ApplyRecord(json.RawMessage(`{"approval_id":"d-none","decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"purchase_preapproval"}}`), waTypes.MuseJID.String())
	found := false
	for _, a := range mgr.List() {
		if a.ID == "d-none" {
			found = true
			if !a.DenyOnly || len(a.Options) != 0 {
				t.Fatalf("expected deny-only card with zero buttons, got %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("deny-only card with no deny option must still be shown")
	}
}

func TestApprovalDecideValidationLifecycleAndOutOfOrderResponses(t *testing.T) {
	h, ctrl, mgr, sends, mu, _, snapshots := makeApprovalHarness(t)

	// Start a bootstrap request concurrently with a decide request.
	if !ctrl.MaybeBootstrap(context.Background()) {
		t.Fatal("expected bootstrap sent")
	}
	mu.Lock()
	bootReqID := (*sends)[0].requestID
	mu.Unlock()

	rec := `{"record":{"approval_id":"ap-flow","editable_message_available":true,"message_revision":3,"decision_options":[{"kind":"allow_once","label_text":"Allow"},{"kind":"deny","label_text":"Deny"}],"payload":{"type":"connector","connector_payload":{"host":"SECRET_HOST"}},"display":{"card_title":"SECRET_QUESTION"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))

	// Wrong revision rejected.
	wrongRev := 2
	if _, err := mgr.Decide(context.Background(), "ap-flow", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &wrongRev}); !errors.Is(err, chatevent.ErrApprovalRevConflict) {
		t.Fatalf("expected ErrApprovalRevConflict, got %v", err)
	}
	// Unoffered option rejected.
	rev := 3
	if _, err := mgr.Decide(context.Background(), "ap-flow", chatmodel.ApprovalDecisionRequest{Decision: "allow_always", MessageRevision: &rev}); !errors.Is(err, chatevent.ErrApprovalOptionDenied) {
		t.Fatalf("expected ErrApprovalOptionDenied, got %v", err)
	}

	// Capture logs to confirm nothing private leaks.
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Valid decide sends exactly once; second concurrent decide returns 409 ErrApprovalInFlight.
	if _, err := mgr.Decide(context.Background(), "ap-flow", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev}); err != nil {
		t.Fatalf("expected decide ok, got %v", err)
	}
	if _, err := mgr.Decide(context.Background(), "ap-flow", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev}); !errors.Is(err, chatevent.ErrApprovalInFlight) {
		t.Fatalf("expected ErrApprovalInFlight, got %v", err)
	}

	mu.Lock()
	decideReqID := (*sends)[1].requestID
	sendCount := len(*sends)
	mu.Unlock()
	if sendCount != 2 {
		t.Fatalf("expected exactly 1 bootstrap + 1 decide sent, got %d", sendCount)
	}

	// Respond to decide BEFORE bootstrap (out of order): must match independently!
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"hitl.approval.decide","body":{}}}`, decideReqID))
	if list := mgr.List(); len(list) != 1 || list[0].State != "sent" {
		t.Fatalf("expected state=sent after decide ok, got %+v", list)
	}
	// Bootstrap response without hitl.snapshot must still ack without failing bootstrap.
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body":{"accepted":["agent.status","identity.updated"]}}}`, bootReqID))

	// Test conflict triggers exactly one forced snapshot refresh.
	rec2 := `{"record":{"approval_id":"ap-conflict","editable_message_available":true,"message_revision":1,"decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"device"},"display":{"card_title":"SECRET_DEV"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec2), ""))
	rev1 := 1
	_, _ = mgr.Decide(context.Background(), "ap-conflict", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev1})
	mu.Lock()
	conflictReqID := (*sends)[len(*sends)-1].requestID
	mu.Unlock()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"error","payload":{"method":"hitl.approval.decide","error_code":"message_revision_conflict","error_message":"TOP_SECRET_CONFLICT_MSG"}}`, conflictReqID))
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	snapsAfterConflict := *snapshots
	mu.Unlock()
	if snapsAfterConflict != 2 {
		t.Fatalf("expected 1 forced snapshot after conflict (total 2), got %d", snapsAfterConflict)
	}
	// Ack snapshot #2 so the timeout test can verify its own forced snapshot refresh.
	mu.Lock()
	snap2ReqID := (*sends)[len(*sends)-1].requestID
	mu.Unlock()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body":{"accepted":["agent.status","identity.updated","hitl.snapshot"]}}}`, snap2ReqID))
	if list := mgr.List(); len(list) < 2 || list[1].State != "pending" || !strings.Contains(list[1].Error, "changed") {
		t.Fatalf("expected conflict card back to pending with message, got %+v", list)
	}

	// Test timeout triggers at most one snapshot refresh and never auto-resends decide.
	rec3 := `{"record":{"approval_id":"ap-timeout","decision_options":[{"kind":"deny","label_text":"Deny"}],"payload":{"type":"network"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec3), ""))
	_, _ = mgr.Decide(context.Background(), "ap-timeout", chatmodel.ApprovalDecisionRequest{Decision: "deny"})
	time.Sleep(180 * time.Millisecond)
	mu.Lock()
	snapsAfterTimeout := *snapshots
	mu.Unlock()
	if snapsAfterTimeout != 3 {
		t.Fatalf("expected 1 forced snapshot after timeout (total 3), got %d", snapsAfterTimeout)
	}
	foundTimeout := false
	for _, a := range mgr.List() {
		if a.ID == "ap-timeout" && a.State == "pending" && strings.Contains(a.Error, "unknown") {
			foundTimeout = true
		}
	}
	if !foundTimeout {
		t.Fatalf("expected timeout card back to pending with unknown status, got %+v", mgr.List())
	}

	_ = w.Close()
	os.Stdout = origStdout
	logged, _ := io.ReadAll(r)
	logStr := string(logged)
	for _, forbidden := range []string{"SECRET_HOST", "SECRET_QUESTION", "SECRET_DEV", "TOP_SECRET_CONFLICT_MSG", "ap-flow", "ap-conflict", "ap-timeout"} {
		if strings.Contains(logStr, forbidden) {
			t.Fatalf("private approval data leaked to log (%s): %s", forbidden, logStr)
		}
	}
}

func TestApprovalReplayDuringInFlightDecide(t *testing.T) {
	// (a) ok, (b) error, (c) timeout must all still resolve after a pending replay.
	for _, tc := range []struct {
		name string
		mode string
	}{
		{"ok", "ok"},
		{"error", "error"},
		{"timeout", "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, mgr, sends, mu, _, snapshots := makeApprovalHarness(t)
			rec := `{"record":{"approval_id":"ap-rep","decision_options":[{"kind":"allow_once","label_text":"Allow"},{"kind":"deny","label_text":"Deny"}],"payload":{"type":"connector"},"display":{"card_title":"Q1"}}}`
			h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
			if _, err := mgr.Decide(context.Background(), "ap-rep", chatmodel.ApprovalDecisionRequest{Decision: "allow_once"}); err != nil {
				t.Fatalf("decide failed: %v", err)
			}
			mu.Lock()
			reqID := (*sends)[0].requestID
			mu.Unlock()

			// Replay same pending record while decision is in flight.
			recReplay := `{"record":{"approval_id":"ap-rep","decision_options":[{"kind":"allow_once","label_text":"Allow"},{"kind":"deny","label_text":"Deny"}],"payload":{"type":"connector"},"display":{"card_title":"Q1 updated"}}}`
			h.HandleEvent(makeHatchEvent(approvalEventJSON(recReplay), ""))
			if got := mgr.List(); len(got) != 1 || got[0].State != "sending" {
				t.Fatalf("replay must keep state=sending while in flight, got %+v", got)
			}

			switch tc.mode {
			case "ok":
				h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"hitl.approval.decide","body":{}}}`, reqID))
				if got := mgr.List(); len(got) != 1 || got[0].State != "sent" {
					t.Fatalf("expected ok response to reach state=sent after replay, got %+v", got)
				}
			case "error":
				h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"error","payload":{"method":"hitl.approval.decide","error_code":"denied"}}`, reqID))
				if got := mgr.List(); len(got) != 1 || got[0].State != "pending" || got[0].Error == "" {
					t.Fatalf("expected error response to return to pending with error after replay, got %+v", got)
				}
			case "timeout":
				time.Sleep(180 * time.Millisecond)
				if got := mgr.List(); len(got) != 1 || got[0].State != "pending" || !strings.Contains(got[0].Error, "unknown") {
					t.Fatalf("expected timeout to fire even after replay, got %+v", got)
				}
				mu.Lock()
				snaps := *snapshots
				mu.Unlock()
				if snaps != 1 {
					t.Fatalf("expected 1 forced snapshot on timeout after replay, got %d", snaps)
				}
			}
		})
	}
}

func TestApprovalSentReplayAndNoPermanentSettle(t *testing.T) {
	h, _, mgr, sends, mu, _, _ := makeApprovalHarness(t, func(o *chatevent.MuseApprovalOptions) {
		o.SentSettleDelay = 90 * time.Millisecond
	})
	rec := `{"record":{"approval_id":"ap-sent","decision_options":[{"kind":"allow_once","label_text":"Allow"}],"payload":{"type":"device"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	_, _ = mgr.Decide(context.Background(), "ap-sent", chatmodel.ApprovalDecisionRequest{Decision: "allow_once"})
	mu.Lock()
	reqID := (*sends)[0].requestID
	mu.Unlock()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"hitl.approval.decide","body":{}}}`, reqID))
	if got := mgr.List(); len(got) != 1 || got[0].State != "sent" {
		t.Fatalf("expected sent state, got %+v", got)
	}
	// Replay while in "sent" must keep "sent" and must not stop sentTimer.
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "sent" {
		t.Fatalf("replay in sent state must stay sent, got %+v", got)
	}
	time.Sleep(140 * time.Millisecond)
	if got := mgr.List(); len(got) != 0 {
		t.Fatalf("expected sentTimer to still remove card after replay, got %+v", got)
	}
	// Because no terminal record arrived, a later pending replay MUST show it again.
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	if got := mgr.List(); len(got) != 1 || got[0].State != "pending" {
		t.Fatalf("onSentSettle must not mark id permanently settled, got %+v", got)
	}
}

func TestApprovalRefreshResetsPerDecisionAndSendErrors(t *testing.T) {
	// 1) Not connected => ErrApprovalSendFailed, NO snapshot refresh.
	h1, _, mgr1, _, mu1, _, snaps1 := makeApprovalHarness(t, func(o *chatevent.MuseApprovalOptions) {
		o.SendDecide = func(context.Context, []byte, string, int64) error {
			return whatsapp.ErrNotConnected
		}
	})
	rec := `{"record":{"approval_id":"ap-err","editable_message_available":true,"message_revision":1,"decision_options":[{"kind":"allow_once","label_text":"Allow"},{"kind":"deny","label_text":"Deny"}],"payload":{"type":"connector"}}}`
	h1.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	rev1 := 1
	a, err := mgr1.Decide(context.Background(), "ap-err", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev1})
	if !errors.Is(err, chatevent.ErrApprovalSendFailed) || !strings.Contains(a.Error, "Could not send") {
		t.Fatalf("expected ErrApprovalSendFailed with could not send, got %v / %q", err, a.Error)
	}
	time.Sleep(40 * time.Millisecond)
	mu1.Lock()
	s1 := *snaps1
	mu1.Unlock()
	if s1 != 0 {
		t.Fatalf("definitely-not-sent error must not trigger snapshot refresh, got %d", s1)
	}

	// 2) Ambiguous send error => ErrApprovalSendUnknown, 1 snapshot refresh.
	h2, _, mgr2, _, mu2, _, snaps2 := makeApprovalHarness(t, func(o *chatevent.MuseApprovalOptions) {
		o.SendDecide = func(context.Context, []byte, string, int64) error {
			return errors.New("write tcp: broken pipe")
		}
	})
	h2.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	a2, err := mgr2.Decide(context.Background(), "ap-err", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev1})
	if !errors.Is(err, chatevent.ErrApprovalSendUnknown) || !strings.Contains(a2.Error, "unknown") {
		t.Fatalf("expected ErrApprovalSendUnknown with unknown error, got %v / %q", err, a2.Error)
	}
	time.Sleep(40 * time.Millisecond)
	mu2.Lock()
	s2 := *snaps2
	mu2.Unlock()
	if s2 != 1 {
		t.Fatalf("ambiguous send error must trigger 1 snapshot refresh, got %d", s2)
	}

	// 3) refreshUsed resets on every new decision.
	h3, _, mgr3, sends3, mu3, _, snaps3 := makeApprovalHarness(t)
	h3.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	_, _ = mgr3.Decide(context.Background(), "ap-err", chatmodel.ApprovalDecisionRequest{Decision: "allow_once", MessageRevision: &rev1})
	mu3.Lock()
	req1 := (*sends3)[0].requestID
	mu3.Unlock()
	h3.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"error","payload":{"method":"hitl.approval.decide","error_code":"message_revision_conflict"}}`, req1))
	time.Sleep(40 * time.Millisecond)
	mu3.Lock()
	snapReqID := (*sends3)[len(*sends3)-1].requestID
	mu3.Unlock()
	h3.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body":{"accepted":["agent.status","identity.updated","hitl.snapshot"]}}}`, snapReqID))

	// Second decision hits timeout and must refresh again.
	_, _ = mgr3.Decide(context.Background(), "ap-err", chatmodel.ApprovalDecisionRequest{Decision: "deny"})
	time.Sleep(180 * time.Millisecond)
	mu3.Lock()
	s3 := *snaps3
	mu3.Unlock()
	if s3 != 2 {
		t.Fatalf("expected refreshUsed reset so both decisions refresh (total 2), got %d", s3)
	}
}

func TestApprovalHandlerDetachesRequestContext(t *testing.T) {
	base := chathandler.NewHandler(nil, nil, nil, nil, nil, nil, nil, nil)
	ctxCanceled := false
	base.SetApprovalHandlers(nil, func(ctx context.Context, _ string, _ chatmodel.ApprovalDecisionRequest) (chatmodel.BotApproval, error) {
		ctxCanceled = ctx.Err() != nil
		return chatmodel.BotApproval{ID: "ap-1", State: "sending"}, nil
	})
	ch := chathandler.NewChatHandler(base)
	r := mux.NewRouter()
	r.HandleFunc("/approvals/{id}/decide", ch.DecideApproval).Methods("POST")

	clientCtx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/approvals/ap-1/decide", strings.NewReader(`{"decision":"deny"}`)).WithContext(clientCtx)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 even with canceled r.Context(), got %d: %s", rec.Code, rec.Body.String())
	}
	if ctxCanceled {
		t.Fatal("decideApproval received canceled request context instead of detached context")
	}
}

func TestApprovalUnknownOptionKindAndNoOptionsVisible(t *testing.T) {
	h, _, mgr, sends, mu, _, _ := makeApprovalHarness(t)

	// Unknown kind preserved between allows and denies, and sent verbatim.
	rec := `{"record":{"approval_id":"ap-unk","decision_options":[{"kind":"deny","label_text":"Deny"},{"kind":"ask_later","label_text":"Ask later"},{"kind":"allow_once","label_text":"Once"}],"payload":{"type":"connector"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(rec), ""))
	list := mgr.List()
	if len(list) != 1 {
		t.Fatalf("expected 1 approval, got %d", len(list))
	}
	gotKinds := []string{list[0].Options[0].Kind, list[0].Options[1].Kind, list[0].Options[2].Kind}
	if strings.Join(gotKinds, ",") != "allow_once,ask_later,deny" {
		t.Fatalf("expected allow_once,ask_later,deny, got %v", gotKinds)
	}
	if _, err := mgr.Decide(context.Background(), "ap-unk", chatmodel.ApprovalDecisionRequest{Decision: "ask_later"}); err != nil {
		t.Fatalf("expected ask_later decide ok, got %v", err)
	}
	mu.Lock()
	sentData := string((*sends)[0].data)
	mu.Unlock()
	if !strings.Contains(sentData, `"decision":"ask_later"`) {
		t.Fatalf("expected unknown option kind sent verbatim, got %s", sentData)
	}

	// Deny-only drops unknown option kinds along with allows.
	recDeny := `{"record":{"approval_id":"ap-unk-deny","decision_options":[{"kind":"ask_later","label_text":"Ask later"},{"kind":"deny","label_text":"Deny"}],"payload":{"type":"purchase_preapproval"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(recDeny), ""))
	for _, a := range mgr.List() {
		if a.ID == "ap-unk-deny" {
			if !a.DenyOnly || len(a.Options) != 1 || a.Options[0].Kind != "deny" {
				t.Fatalf("deny-only must exclude unknown option kind, got %+v", a.Options)
			}
		}
	}

	// Pending record with NO usable options MUST still be shown.
	recEmpty := `{"record":{"approval_id":"ap-empty","decision_options":[],"payload":{"type":"connector"},"display":{"card_title":"Phone only"}}}`
	h.HandleEvent(makeHatchEvent(approvalEventJSON(recEmpty), ""))
	foundEmpty := false
	for _, a := range mgr.List() {
		if a.ID == "ap-empty" {
			foundEmpty = true
			if a.State != "pending" || a.DenyOnly || len(a.Options) != 0 {
				t.Fatalf("unexpected empty-options approval: %+v", a)
			}
		}
	}
	if !foundEmpty {
		t.Fatal("pending record without options must still be visible")
	}
}
