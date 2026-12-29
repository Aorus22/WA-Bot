package event_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	waAICommon "go.mau.fi/whatsmeow/proto/waAICommon"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	chatevent "wa-bot/internal/modules/chat/event"
	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodule "wa-bot/internal/modules/group"
)

type recordedEvent struct {
	msgType string
	payload map[string]interface{}
}

type typingRecorder struct {
	mu     sync.Mutex
	store  *chatrepo.MessageStore
	events []recordedEvent
}

func (r *typingRecorder) BroadcastMessage(msgType string, payload interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := map[string]interface{}{}
	if m, ok := payload.(map[string]interface{}); ok {
		for k, v := range m {
			copied[k] = v
		}
	}
	r.events = append(r.events, recordedEvent{msgType: msgType, payload: copied})
}

func (r *typingRecorder) SaveAndBroadcastMessage(msg *chatrepo.Message) {
	if r.store != nil {
		_ = r.store.SaveMessage(msg)
	}
	r.BroadcastMessage("new_message", map[string]interface{}{
		"id":     msg.ID,
		"chatId": msg.ChatID,
		"from":   msg.From,
	})
}

func (r *typingRecorder) snapshot() []recordedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedEvent, len(r.events))
	copy(out, r.events)
	return out
}

func (r *typingRecorder) presenceEvents() []recordedEvent {
	all := r.snapshot()
	var out []recordedEvent
	for _, ev := range all {
		if ev.msgType == "chat_presence" {
			out = append(out, ev)
		}
	}
	return out
}

func (r *typingRecorder) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = nil
}

func newTypingTestEnv(t *testing.T, renew, maxWait, realGrace time.Duration) (*chatevent.WhatsAppEventHandler, *chatrepo.MessageStore, *typingRecorder, *chatevent.BotTypingTracker, func(time.Duration)) {
	t.Helper()
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SharedDB().OnInit(groupmodule.Migrate); err != nil {
		t.Fatal(err)
	}
	rec := &typingRecorder{store: store}
	var clockMu sync.Mutex
	curNow := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	h := chatevent.NewWhatsAppEventHandler(nil, nil, nil)
	h.SetMessageStore(store)
	h.SetHTTPServer(rec)
	tracker := chatevent.NewBotTypingTracker(chatevent.BotTypingOptions{
		Now:           nowFn,
		RenewInterval: renew,
		MaxWait:       maxWait,
		RealGrace:     realGrace,
		MaxMessageAge: 30 * time.Second,
		Emit: func(chatID, sender, senderName, state, media string) {
			rec.BroadcastMessage("chat_presence", map[string]interface{}{
				"chatId":     chatID,
				"sender":     sender,
				"senderName": senderName,
				"state":      state,
				"media":      media,
			})
		},
	})
	h.SetBotTypingTracker(tracker)
	t.Cleanup(func() { tracker.Shutdown() })
	return h, store, rec, tracker, advance
}

func waitForCount(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func emptyStreamingRichProto() *waE2E.Message {
	return &waE2E.Message{
		RichResponseMessage: &waE2E.AIRichResponseMessage{
			UnifiedResponse: &waAICommon.AIRichResponseUnifiedResponse{Data: []byte(`{"response_id":"r0","sections":[]}`)},
		},
	}
}

func TestBotTypingStartRenewReactionAndStopOnContent(t *testing.T) {
	h, _, rec, tracker, _ := newTypingTestEnv(t, 25*time.Millisecond, 500*time.Millisecond, 200*time.Millisecond)
	base := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)

	// Start via outgoing app message to Muse.
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "u1", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "halo", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})

	// Expect initial composing + at least 2 renewals.
	waitForCount(t, func() bool {
		evs := rec.presenceEvents()
		return len(evs) >= 3
	}, "expected initial composing plus renewals")
	first := rec.presenceEvents()[0].payload
	if first["chatId"] != waTypes.MuseJID.String() || first["sender"] != waTypes.MuseJID.String() || first["senderName"] != "Muse" || first["state"] != "composing" {
		t.Fatalf("unexpected composing payload: %+v", first)
	}

	// Reaction from Muse must NOT stop typing.
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "rx1",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
			Timestamp:     base.Add(2 * time.Second),
		},
		Message: &waE2E.Message{
			ReactionMessage: &waE2E.ReactionMessage{
				Key:  &waCommon.MessageKey{ID: proto.String("u1"), RemoteJID: proto.String(waTypes.MuseJID.String()), FromMe: proto.Bool(true)},
				Text: proto.String("✨"),
			},
		},
	})
	if _, active := tracker.Elapsed(waTypes.MuseJID.String(), waTypes.MuseJID.String()); !active {
		t.Fatal("reaction from bot must not stop typing wait")
	}

	// Empty streaming rich response (renders "Thinking..." bubble) stops dots BEFORE new_message.
	rec.clear()
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "ai-empty",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
			Timestamp:     base.Add(3 * time.Second),
			MsgBotInfo:    waTypes.MsgBotInfo{EditType: waTypes.EditTypeFirst, EditTargetID: "ai-empty"},
		},
		Message: emptyStreamingRichProto(),
	})
	all := rec.snapshot()
	pauseIdx, msgIdx := -1, -1
	for i, ev := range all {
		if ev.msgType == "chat_presence" && ev.payload["state"] == "paused" && pauseIdx == -1 {
			pauseIdx = i
		}
		if ev.msgType == "new_message" && msgIdx == -1 {
			msgIdx = i
		}
	}
	if pauseIdx == -1 || msgIdx == -1 || pauseIdx > msgIdx {
		t.Fatalf("expected paused before new_message on placeholder rich response, got %+v", all)
	}
	if _, active := tracker.Elapsed(waTypes.MuseJID.String(), waTypes.MuseJID.String()); active {
		t.Fatal("wait should be stopped after placeholder rich response")
	}

	// Direct text reply from legacy Meta AI also stops its wait cleanly.
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "u-leg", ChatID: waTypes.MetaAIJID.String(), From: "me", To: waTypes.MetaAIJID.String(),
		Content: "hi", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})
	if _, active := tracker.Elapsed(waTypes.MetaAIJID.String(), waTypes.MetaAIJID.String()); !active {
		t.Fatal("legacy Meta AI DM must start typing wait")
	}
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "leg-reply",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MetaAIJID, Sender: waTypes.MetaAIJID},
			Timestamp:     base.Add(time.Second),
		},
		Message: &waE2E.Message{Conversation: proto.String("hello back")},
	})
	if _, active := tracker.Elapsed(waTypes.MetaAIJID.String(), waTypes.MetaAIJID.String()); active {
		t.Fatal("plain text reply from bot must stop typing wait")
	}
}

func TestBotTypingTimeoutRestartAndGuards(t *testing.T) {
	h, _, rec, tracker, advance := newTypingTestEnv(t, 25*time.Millisecond, 90*time.Millisecond, 200*time.Millisecond)
	base := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)

	// Failed send does not start.
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "f1", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "fail", Timestamp: base.UnixMilli(), Status: "failed", Type: "text",
	})
	// Old / replayed message does not start.
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "old1", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "old", Timestamp: base.Add(-45 * time.Second).UnixMilli(), Status: "sent", Type: "text",
	})
	if len(rec.presenceEvents()) != 0 {
		t.Fatalf("failed/old sends must emit nothing, got %+v", rec.presenceEvents())
	}

	// Phone fromMe message starts wait; duplicate same ID does not emit twice.
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "p1",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, IsFromMe: true},
			Timestamp:     base,
		},
		Message: &waE2E.Message{Conversation: proto.String("from phone")},
	})
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "p1", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "from phone", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})
	if count := len(rec.presenceEvents()); count != 1 {
		t.Fatalf("expected exactly 1 composing event after duplicate msgID, got %d", count)
	}

	// Second message restarts the wait (one timer, fresh composing).
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "p2", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "second", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})
	if count := len(rec.presenceEvents()); count != 2 {
		t.Fatalf("expected second message to restart wait with new composing, got %d", count)
	}

	// Advance clock past maxWait so timer emits paused on next tick.
	advance(100 * time.Millisecond)
	waitForCount(t, func() bool {
		evs := rec.presenceEvents()
		return len(evs) > 0 && evs[len(evs)-1].payload["state"] == "paused"
	}, "expected timeout to emit paused")
	if _, active := tracker.Elapsed(waTypes.MuseJID.String(), waTypes.MuseJID.String()); active {
		t.Fatal("wait must be removed after timeout")
	}
}

func TestBotTypingGroupMentionReplyAndNoMention(t *testing.T) {
	h, store, rec, tracker, _ := newTypingTestEnv(t, 40*time.Millisecond, 500*time.Millisecond, 200*time.Millisecond)
	base := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	group := waTypes.NewJID("120363000000000111", waTypes.GroupServer)
	person := waTypes.NewJID("628111111111", waTypes.DefaultUserServer)

	// Group message without bot mention or bot reply does NOT start.
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "g-plain", ChatID: group.String(), From: "me", To: group.String(),
		Content: "hello folks", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
		Extra: &chatrepo.MessageExtra{Mentions: []string{person.String()}},
	})
	if len(rec.presenceEvents()) != 0 {
		t.Fatalf("ordinary group message must not start bot typing: %+v", rec.presenceEvents())
	}

	// Group message mentioning inline Meta AI starts with senderName "Meta AI".
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "g-mention", ChatID: group.String(), From: "me", To: group.String(),
		Content: "@867051314767696 hi", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
		Extra: &chatrepo.MessageExtra{Mentions: []string{waTypes.NewMetaAIJID.String()}},
	})
	evs := rec.presenceEvents()
	if len(evs) != 1 || evs[0].payload["chatId"] != group.String() || evs[0].payload["senderName"] != "Meta AI" || evs[0].payload["state"] != "composing" {
		t.Fatalf("unexpected group mention event: %+v", evs)
	}

	// Rich answer from bot in the group stops it (even if delivered under legacy MetaAIJID).
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "g-ans",
			MessageSource: waTypes.MessageSource{Chat: group, Sender: waTypes.MetaAIJID, IsGroup: true},
			Timestamp:     base.Add(time.Second),
		},
		Message: richProto("group answer"),
	})
	if _, active := tracker.Elapsed(group.String(), waTypes.NewMetaAIJID.String()); active {
		t.Fatal("group bot answer must stop typing wait")
	}

	// Reply to a stored bot message in the group also starts waiting.
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "bot-orig", ChatID: group.String(), From: waTypes.NewMetaAIJID.String(), To: "me",
		Content: "earlier answer", Timestamp: base.Add(-10 * time.Second).UnixMilli(), Status: "received", Type: "text",
	}); err != nil {
		t.Fatal(err)
	}
	rec.clear()
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "g-reply", ChatID: group.String(), From: "me", To: group.String(),
		Content: "follow up", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
		ReplyToID: "bot-orig",
	})
	evs = rec.presenceEvents()
	if len(evs) != 1 || evs[0].payload["senderName"] != "Meta AI" || evs[0].payload["state"] != "composing" {
		t.Fatalf("group reply to bot must start typing wait: %+v", evs)
	}
}

func TestBotTypingRealPresencePriorityStopAllAndAIMetaLog(t *testing.T) {
	h, _, rec, tracker, _ := newTypingTestEnv(t, 25*time.Millisecond, 500*time.Millisecond, 150*time.Millisecond)
	base := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)

	h.ObserveOutgoing(&chatrepo.Message{
		ID: "m1", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "draw", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})

	// Capture stdout to verify AI_METADATA_OPERATION diagnostic log contains field names only.
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "SECRET_MSG_ID_12345",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
			Timestamp:     base.Add(time.Second),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_AI_METADATA_OPERATION.Enum(),
				Key:  &waCommon.MessageKey{ID: proto.String("SECRET_TARGET_67890")},
			},
		},
	})
	w.Close()
	os.Stdout = origStdout
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	r.Close()
	logged := buf.String()
	if !strings.Contains(logged, "[MUSE_META]") || !strings.Contains(logged, "event=") || !strings.Contains(logged, "code=") || !strings.Contains(logged, "outcome=") {
		t.Fatalf("expected concise [MUSE_META] log line, got %q", logged)
	}
	if strings.Contains(logged, "SECRET_MSG_ID_12345") || strings.Contains(logged, "SECRET_TARGET_67890") {
		t.Fatalf("MUSE_META log leaked IDs/values: %q", logged)
	}

	// Real composing from bot suppresses synthetic renewals while fresh.
	rec.clear()
	h.HandleEvent(&events.ChatPresence{
		MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
		State:         waTypes.ChatPresenceComposing,
		Media:         waTypes.ChatPresenceMediaText,
	})
	time.Sleep(85 * time.Millisecond)
	if count := len(rec.presenceEvents()); count != 1 {
		t.Fatalf("expected only the 1 real composing event without synthetic flicker, got %d (%+v)", count, rec.presenceEvents())
	}

	// Real paused from bot ends our wait with no duplicate paused.
	rec.clear()
	h.HandleEvent(&events.ChatPresence{
		MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
		State:         waTypes.ChatPresencePaused,
	})
	if count := len(rec.presenceEvents()); count != 1 {
		t.Fatalf("expected exactly 1 real paused event without duplicate, got %d", count)
	}
	if _, active := tracker.Elapsed(waTypes.MuseJID.String(), waTypes.MuseJID.String()); active {
		t.Fatal("real paused must end synthetic wait")
	}

	// Disconnect clears active waits with paused.
	rec.clear()
	h.ObserveOutgoing(&chatrepo.Message{
		ID: "m2", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "again", Timestamp: base.UnixMilli(), Status: "sent", Type: "text",
	})
	h.HandleEvent(&events.Disconnected{})
	evs := rec.presenceEvents()
	if len(evs) != 2 || evs[0].payload["state"] != "composing" || evs[1].payload["state"] != "paused" {
		t.Fatalf("expected disconnect to emit paused, got %+v", evs)
	}
}
