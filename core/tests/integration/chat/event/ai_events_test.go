package event_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	waAICommon "go.mau.fi/whatsmeow/proto/waAICommon"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	aiservice "wa-bot/internal/modules/ai/service"
	chatevent "wa-bot/internal/modules/chat/event"
	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodule "wa-bot/internal/modules/group"
	histservice "wa-bot/internal/modules/history/service"
)

type spyLua struct {
	called int
}

func (s *spyLua) ExecuteTriggers(context.Context, *chatmodel.IncomingMessage) (bool, error) {
	s.called++
	return false, nil
}
func (s *spyLua) TestTrigger(context.Context, string, string, string) (map[string]interface{}, error) {
	return nil, nil
}

func richProto(text string) *waE2E.Message {
	data := `{"response_id":"r1","sections":[{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"GenAIMarkdownTextUXPrimitive","text":"` + text + `"}}}]}`
	return &waE2E.Message{
		RichResponseMessage: &waE2E.AIRichResponseMessage{
			UnifiedResponse: &waAICommon.AIRichResponseUnifiedResponse{Data: []byte(data)},
		},
	}
}

func TestBotGuardAndAIMetadataOperation(t *testing.T) {
	cases := []struct {
		name   string
		chat   waTypes.JID
		sender waTypes.JID
		want   bool
	}{
		{"muse dm", waTypes.MuseJID, waTypes.MuseJID, true},
		{"new meta ai dm", waTypes.NewMetaAIJID, waTypes.NewMetaAIJID, true},
		{"legacy meta ai dm", waTypes.MetaAIJID, waTypes.MetaAIJID, true},
		{"other 1313555 bot", waTypes.NewJID("13135550099", waTypes.DefaultUserServer), waTypes.NewJID("13135550099", waTypes.DefaultUserServer), true},
		{"bot in group", waTypes.NewJID("120363000", waTypes.GroupServer), waTypes.NewMetaAIJID, true},
		{"human dm", waTypes.NewJID("628111111", waTypes.DefaultUserServer), waTypes.NewJID("628111111", waTypes.DefaultUserServer), false},
		{"human in group", waTypes.NewJID("120363000", waTypes.GroupServer), waTypes.NewJID("628111111", waTypes.DefaultUserServer), false},
	}
	for _, tc := range cases {
		evt := &events.Message{Info: waTypes.MessageInfo{MessageSource: waTypes.MessageSource{Chat: tc.chat, Sender: tc.sender, IsGroup: tc.chat.Server == waTypes.GroupServer}}}
		if got := chatevent.IsBotMessage(evt, tc.sender); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	lua := &spyLua{}
	var aiCalls atomic.Int32
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer aiSrv.Close()
	aiCli := aiservice.NewAIClient(aiSrv.URL)
	rec := &broadcastRecorder{}
	h := chatevent.NewWhatsAppEventHandler(nil, nil, nil)
	h.SetMessageStore(store)
	h.SetHTTPServer(rec)
	h.SetLuaService(lua)
	h.SetAIClient(aiCli)

	// AI_METADATA_OPERATION must return immediately with no DB row or broadcast.
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "meta-op-1",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
			Timestamp:     time.Now(),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_AI_METADATA_OPERATION.Enum()},
		},
	})
	if store.HasMessage("meta-op-1") || len(rec.types) != 0 {
		t.Fatalf("AI_METADATA_OPERATION was not dropped early: stored=%v broadcasts=%v", store.HasMessage("meta-op-1"), rec.types)
	}

	// Plain bot text message in a group must never invoke Lua triggers.
	group := waTypes.NewJID("120363000", waTypes.GroupServer)
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "bot-grp-1",
			MessageSource: waTypes.MessageSource{Chat: group, Sender: waTypes.NewMetaAIJID, IsGroup: true},
			Timestamp:     time.Now(),
		},
		Message: &waE2E.Message{Conversation: proto.String("!ping")},
	})
	time.Sleep(50 * time.Millisecond)
	if lua.called != 0 {
		t.Fatalf("bot message reached Lua triggers (%d calls)", lua.called)
	}

	// Edited bot rich response also never invokes Lua triggers.
	h.HandleEvent(&events.Message{
		Info: waTypes.MessageInfo{
			ID:            "bot-edit-1",
			MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
			Timestamp:     time.Now(),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
				Key:           &waCommon.MessageKey{ID: proto.String("bot-stream-1")},
				TimestampMS:   proto.Int64(time.Now().UnixMilli()),
				EditedMessage: richProto("streamed text"),
			},
		},
	})
	time.Sleep(50 * time.Millisecond)
	if lua.called != 0 {
		t.Fatalf("edited bot message reached Lua triggers (%d calls)", lua.called)
	}
	if aiCalls.Load() != 0 {
		t.Fatalf("bot message reached AI companion (%d calls)", aiCalls.Load())
	}
}

func TestAIStreamingOrdersAndNoEditedLabel(t *testing.T) {
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SharedDB().OnInit(groupmodule.Migrate); err != nil {
		t.Fatal(err)
	}
	rec := &broadcastRecorder{}
	h := chatevent.NewWhatsAppEventHandler(nil, nil, nil)
	h.SetMessageStore(store)
	h.SetHTTPServer(rec)

	base := time.Now().UnixMilli()
	sendChunk := func(envID, targetID string, editType waTypes.BotEditType, ts int64, text string) {
		h.HandleEvent(&events.Message{
			Info: waTypes.MessageInfo{
				ID:            envID,
				MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID},
				Timestamp:     time.UnixMilli(ts),
				PushName:      "Meta AI",
				MsgBotInfo:    waTypes.MsgBotInfo{EditType: editType, EditTargetID: targetID},
			},
			Message: &waE2E.Message{
				ProtocolMessage: &waE2E.ProtocolMessage{
					Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
					Key:           &waCommon.MessageKey{ID: proto.String(targetID)},
					TimestampMS:   proto.Int64(ts),
					EditedMessage: richProto(text),
				},
			},
		})
	}

	// Edit arrives before original: inserted cleanly with 1 unread and 1 new_message.
	sendChunk("e2", "ai-1", waTypes.EditTypeInner, base+200, "chunk 2")
	// Late older edit arrives: must be ignored.
	sendChunk("e1", "ai-1", waTypes.EditTypeFirst, base+100, "chunk 1 stale")
	// Final chunk arrives: updates in place without extra.edits or unread bump.
	sendChunk("e3", "ai-1", waTypes.EditTypeLast, base+300, "final answer")
	// Late non-final chunk after final: must be ignored even with higher timestamp.
	sendChunk("e4", "ai-1", waTypes.EditTypeInner, base+400, "late non-final")

	stored, err := store.GetMessageByID("ai-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Content != "final answer" {
		t.Fatalf("content = %q, want final answer", stored.Content)
	}
	if stored.Extra == nil || stored.Extra.AI == nil {
		t.Fatalf("missing extra.ai: %+v", stored.Extra)
	}
	if len(stored.Extra.Edits) != 0 || stored.Extra.EditedAt != 0 {
		t.Fatalf("streamed answer must not populate edit history: %+v", stored.Extra)
	}
	if stored.Extra.AI.Streaming || !stored.Extra.AI.Final {
		t.Fatalf("expected finalized non-streaming AI meta: %+v", stored.Extra.AI)
	}

	chats, err := store.GetChats()
	if err != nil || len(chats) != 1 {
		t.Fatalf("chats = %+v err=%v", chats, err)
	}
	if chats[0].Unread != 1 {
		t.Fatalf("unread = %d, want 1", chats[0].Unread)
	}
	if chats[0].Name != "Muse" {
		t.Fatalf("chat name = %q, want Muse (not push name Meta AI)", chats[0].Name)
	}

	newMsgCount := 0
	for _, typ := range rec.types {
		if typ == "new_message" {
			newMsgCount++
		}
	}
	if newMsgCount != 1 {
		t.Fatalf("new_message broadcasts = %d, want 1 (%v)", newMsgCount, rec.types)
	}
}

func TestRepairAIHistoryRespectsClearAndScopeAndIsIdempotent(t *testing.T) {
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SharedDB().OnInit(groupmodule.Migrate); err != nil {
		t.Fatal(err)
	}

	const clearTS = int64(1_700_000_000_000)
	// Existing cleared message before clearTS + visible message after clearTS.
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "u-old", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "old", Timestamp: clearTS - 10_000, Status: "sent", Type: "text", ChatName: "Meta AI",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "u-new", ChatID: waTypes.MuseJID.String(), From: "me", To: waTypes.MuseJID.String(),
		Content: "new", Timestamp: clearTS + 10_000, Status: "sent", Type: "text", ChatName: "Muse",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkChatCleared(waTypes.MuseJID.String(), clearTS); err != nil {
		t.Fatal(err)
	}

	stage := func(chatID, msgID string, ts int64, msg *waE2E.Message, fromMe bool) {
		raw, err := proto.Marshal(&waWeb.WebMessageInfo{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String(chatID),
				ID:        proto.String(msgID),
				FromMe:    proto.Bool(fromMe),
			},
			MessageTimestamp: proto.Uint64(uint64(ts / 1000)),
			Message:          msg,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.StageHistoryConversation(chatrepo.HistoryConversation{ChatID: chatID}, []chatrepo.StagedHistoryMessage{{
			ChatID: chatID, MessageID: msgID, Timestamp: ts, Raw: raw,
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ImportHistoryBatch(chatID, []chatrepo.StagedHistoryMessage{{
			ChatID: chatID, MessageID: msgID, Timestamp: ts, Raw: raw,
		}}, nil); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Pre-clear Muse rich response (must be recovered HIDDEN with deleted_at).
	stage(waTypes.MuseJID.String(), "muse-pre", clearTS-5000, richProto("hidden answer"), false)
	// 2. Post-clear Muse rich response edit (target ID differs from envelope ID; must be VISIBLE).
	stage(waTypes.MuseJID.String(), "muse-env", clearTS+20000, &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{
			Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:           &waCommon.MessageKey{ID: proto.String("muse-post")},
			TimestampMS:   proto.Int64(clearTS + 20000),
			EditedMessage: richProto("visible answer"),
		},
	}, false)
	// 3. Post-clear Muse album + associated image.
	stage(waTypes.MuseJID.String(), "muse-album", clearTS+25000, &waE2E.Message{
		AlbumMessage: &waE2E.AlbumMessage{ExpectedImageCount: proto.Uint32(1)},
	}, false)
	stage(waTypes.MuseJID.String(), "muse-album-img1", clearTS+26000, &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{Caption: proto.String("pic")},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType:  waE2E.MessageAssociation_MEDIA_ALBUM.Enum(),
				ParentMessageKey: &waCommon.MessageKey{ID: proto.String("muse-album")},
			},
		},
	}, false)
	// 4. Non-bot chat forwarded rich response (must be recovered).
	humanChat := "628999999@s.whatsapp.net"
	stage(humanChat, "fwd-ai-1", clearTS+30000, &waE2E.Message{
		BotForwardedMessage: &waE2E.FutureProofMessage{Message: richProto("forwarded ai")},
	}, false)
	// 5. Non-bot chat ordinary missing message (must NOT be resurfaced).
	stage(humanChat, "other-skip", clearTS+31000, &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_HISTORY_SYNC_NOTIFICATION.Enum()},
	}, false)

	// Force stale name on Muse chat to confirm repair fixes it.
	_ = store.UpdateChatName(waTypes.MuseJID.String(), "Meta AI")

	stats1, err := chatevent.RepairAIHistory(store, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats1.RecoveredVisible != 3 || stats1.RecoveredHidden != 1 || stats1.AlbumItemsAdded != 1 {
		t.Fatalf("unexpected repair stats: %+v", stats1)
	}
	if store.HasMessage("other-skip") {
		t.Fatal("non-bot non-rich-response row should not be recovered")
	}

	// Pre-clear message must stay hidden from GetMessages.
	visibleMuse, err := store.GetMessages(waTypes.MuseJID.String(), 50, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range visibleMuse {
		if m.ID == "muse-pre" {
			t.Fatal("pre-clear repaired message must stay hidden")
		}
	}
	albumMsg, err := store.GetMessageByID("muse-album")
	if err != nil || albumMsg.Extra == nil || albumMsg.Extra.Album == nil || len(albumMsg.Extra.Album.Items) != 1 {
		t.Fatalf("album not repaired properly: %+v err=%v", albumMsg, err)
	}
	fwdMsg, err := store.GetMessageByID("fwd-ai-1")
	if err != nil || fwdMsg.Content != "forwarded ai" || !fwdMsg.Forwarded {
		t.Fatalf("forwarded AI message not repaired properly: %+v err=%v", fwdMsg, err)
	}
	chats, err := store.GetChats()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chats {
		if c.Unread != 0 {
			t.Fatalf("repair must not raise unread counts: %+v", c)
		}
		if c.ID == waTypes.MuseJID.String() {
			if c.Name != "Muse" {
				t.Fatalf("Muse chat name = %q, want Muse", c.Name)
			}
			if c.Bot != "muse" {
				t.Fatalf("Muse chat bot = %q, want muse", c.Bot)
			}
		}
		if c.ID == humanChat && c.Bot != "" {
			t.Fatalf("human chat bot = %q, want empty", c.Bot)
		}
	}

	// Second run must be idempotent.
	stats2, err := chatevent.RepairAIHistory(store, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats2.RecoveredVisible != 0 || stats2.RecoveredHidden != 0 || stats2.AlbumItemsAdded != 0 {
		t.Fatalf("second repair run was not idempotent: %+v", stats2)
	}

	// Custom user-set contact name wins over default bot name.
	if _, err := store.RepairBotNames(func(jid string) string {
		if jid == waTypes.MuseJID.String() {
			return "My Assistant"
		}
		return ""
	}); err != nil {
		t.Fatal(err)
	}
	chats, err = store.GetChats()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chats {
		if c.ID == waTypes.MuseJID.String() && c.Name != "My Assistant" {
			t.Fatalf("custom contact name did not win: %q", c.Name)
		}
	}
}

func TestHistoryProjectAndFailedRowNotMarkedImported(t *testing.T) {
	chat := waTypes.MuseJID
	// 1. Rich response edit projects under target ID.
	evt := &events.Message{
		Info: waTypes.MessageInfo{
			ID:            "env-id",
			MessageSource: waTypes.MessageSource{Chat: chat, Sender: chat},
			Timestamp:     time.UnixMilli(5000),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
				Key:           &waCommon.MessageKey{ID: proto.String("target-id")},
				EditedMessage: richProto("from history"),
			},
		},
	}
	item, err := histservice.ProjectHistoricalItem(evt, chat.String())
	if err != nil || item == nil || item.Message.ID != "target-id" || item.Message.Content != "from history" || item.Message.Extra == nil || item.Message.Extra.AI == nil {
		t.Fatalf("unexpected history rich response projection: %+v err=%v", item, err)
	}
	if item.Message.Extra.AI.Streaming {
		t.Fatalf("history rich response must not be streaming")
	}

	// 2. Failed history row is kept imported=0 and capped by import_attempts.
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	bad := chatrepo.StagedHistoryMessage{ChatID: chat.String(), MessageID: "bad-1", Timestamp: 1000, Raw: []byte("corrupt")}
	if err := store.StageHistoryConversation(chatrepo.HistoryConversation{ChatID: chat.String()}, []chatrepo.StagedHistoryMessage{bad}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.RecordHistoryImportFailure(bad.ChatID, bad.MessageID, "decode error"); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := store.PendingHistory(chat.String(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("corrupt row should stop being returned after max attempts, got %d", len(pending))
	}
	_, pendingCount, err := store.PendingHistoryCounts()
	if err != nil || pendingCount != 0 {
		t.Fatalf("pendingCount = %d err=%v, want 0", pendingCount, err)
	}
}

func TestAIResponseOwnershipAndLatePreviewGuards(t *testing.T) {
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SharedDB().OnInit(groupmodule.Migrate); err != nil {
		t.Fatal(err)
	}
	rec := &broadcastRecorder{}
	h := chatevent.NewWhatsAppEventHandler(nil, nil, nil)
	h.SetMessageStore(store)
	h.SetHTTPServer(rec)

	groupA := waTypes.NewJID("120363000000000001", waTypes.GroupServer)
	groupB := waTypes.NewJID("120363000000000002", waTypes.GroupServer)
	alice := waTypes.NewJID("628111111111", waTypes.DefaultUserServer)
	aliceLID := waTypes.NewJID("999000111", waTypes.HiddenUserServer)
	bob := waTypes.NewJID("628222222222", waTypes.DefaultUserServer)
	if err := store.SaveLIDMapping(aliceLID.String(), alice.String()); err != nil {
		t.Fatal(err)
	}

	const base = int64(1_700_000_000_000)

	// Seed Alice's message in groupA (stored via LID) and my own message in groupA.
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "alice-msg", ChatID: groupA.String(), From: aliceLID.String(), To: "me",
		Content: "original alice", Timestamp: base, Status: "received", Type: "text",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "my-msg", ChatID: groupA.String(), From: "me", To: groupA.String(),
		Content: "original mine", Timestamp: base + 100, Status: "sent", Type: "text",
	}); err != nil {
		t.Fatal(err)
	}

	sendRichEdit := func(chat, sender waTypes.JID, fromMe bool, envID, targetID string, editType waTypes.BotEditType, ts int64, text string) {
		h.HandleEvent(&events.Message{
			Info: waTypes.MessageInfo{
				ID: envID,
				MessageSource: waTypes.MessageSource{
					Chat:     chat,
					Sender:   sender,
					IsGroup:  chat.Server == waTypes.GroupServer,
					IsFromMe: fromMe,
				},
				Timestamp:  time.UnixMilli(ts),
				MsgBotInfo: waTypes.MsgBotInfo{EditType: editType, EditTargetID: targetID},
			},
			Message: &waE2E.Message{
				ProtocolMessage: &waE2E.ProtocolMessage{
					Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
					Key:           &waCommon.MessageKey{ID: proto.String(targetID)},
					TimestampMS:   proto.Int64(ts),
					EditedMessage: richProto(text),
				},
			},
		})
	}

	// 1. Another sender in the same group cannot overwrite Alice's message.
	rec.types = nil
	sendRichEdit(groupA, bob, false, "spoof-1", "alice-msg", waTypes.EditTypeLast, base+200, "pwned by bob")
	if len(rec.types) != 0 {
		t.Fatalf("bob spoof must broadcast nothing, got %v", rec.types)
	}
	got, err := store.GetMessageByID("alice-msg")
	if err != nil || got.Content != "original alice" || (got.Extra != nil && got.Extra.AI != nil) {
		t.Fatalf("alice-msg was altered by bob: %+v err=%v", got, err)
	}

	// 2. Same message ID referenced from another chat is ignored (even by Alice herself).
	rec.types = nil
	sendRichEdit(groupB, alice, false, "spoof-2", "alice-msg", waTypes.EditTypeLast, base+300, "wrong chat")
	if len(rec.types) != 0 {
		t.Fatalf("cross-chat edit must broadcast nothing, got %v", rec.types)
	}
	got, err = store.GetMessageByID("alice-msg")
	if err != nil || got.Content != "original alice" {
		t.Fatalf("alice-msg was altered across chats: %+v err=%v", got, err)
	}

	// 3. Another sender cannot overwrite "me"'s message, and "me" cannot overwrite Alice's message.
	rec.types = nil
	sendRichEdit(groupA, bob, false, "spoof-3", "my-msg", waTypes.EditTypeLast, base+350, "bob vs me")
	sendRichEdit(groupA, alice, true, "spoof-4", "alice-msg", waTypes.EditTypeLast, base+360, "me vs alice")
	if len(rec.types) != 0 {
		t.Fatalf("me mismatch edits must broadcast nothing, got %v", rec.types)
	}
	if m, _ := store.GetMessageByID("my-msg"); m.Content != "original mine" {
		t.Fatalf("my-msg was altered: %+v", m)
	}
	if m, _ := store.GetMessageByID("alice-msg"); m.Content != "original alice" {
		t.Fatalf("alice-msg was altered by me: %+v", m)
	}

	// 4. Same sender (via PN matching stored LID alias) editing their own non-AI row preserves old text in extra.edits.
	rec.types = nil
	sendRichEdit(groupA, alice, false, "alice-edit", "alice-msg", waTypes.EditTypeLast, base+400, "alice rich replacement")
	got, err = store.GetMessageByID("alice-msg")
	if err != nil || got.Content != "alice rich replacement" {
		t.Fatalf("alice alias edit failed: %+v err=%v", got, err)
	}
	if got.Extra == nil || got.Extra.AI == nil || len(got.Extra.Edits) != 1 || got.Extra.Edits[0].Content != "original alice" {
		t.Fatalf("non-AI row edit must preserve old text in extra.edits: %+v", got.Extra)
	}
	if got.Extra.EditedAt != base+400 {
		t.Fatalf("editedAt = %d, want %d", got.Extra.EditedAt, base+400)
	}

	// 5. Bot's own streamed updates still work cleanly in a group (no extra.edits).
	sendRichEdit(groupA, waTypes.NewMetaAIJID, false, "bot-g1", "bot-group-ans", waTypes.EditTypeFirst, base+500, "thinking...")
	sendRichEdit(groupA, waTypes.NewMetaAIJID, false, "bot-g2", "bot-group-ans", waTypes.EditTypeLast, base+600, "group answer")
	botMsg, err := store.GetMessageByID("bot-group-ans")
	if err != nil || botMsg.Content != "group answer" || botMsg.Extra == nil || botMsg.Extra.AI == nil || len(botMsg.Extra.Edits) != 0 {
		t.Fatalf("bot group streaming failed: %+v err=%v", botMsg, err)
	}

	// 6. ImportHistoryBatch and InsertRepairedMessage reject wrong sender, wrong chat, and non-AI rows.
	if err := store.SaveMessage(&chatrepo.Message{
		ID: "plain-bot", ChatID: waTypes.MuseJID.String(), From: waTypes.MuseJID.String(), To: "me",
		Content: "keep plain", Timestamp: base + 700, Status: "received", Type: "text",
	}); err != nil {
		t.Fatal(err)
	}
	spoofAI := &chatrepo.AIResponseMeta{Assistant: "other", Final: true, VersionTS: base + 900, Blocks: []chatrepo.AIBlock{{Type: "markdown", Text: "spoof"}}}
	spoofMsg := chatrepo.Message{
		ID: "bot-group-ans", ChatID: groupA.String(), From: bob.String(), To: "me",
		Content: "bob history spoof", Timestamp: base + 900, Status: "received", Type: "text",
		Extra: &chatrepo.MessageExtra{AI: spoofAI},
	}
	if _, err := store.ImportHistoryBatch(groupA.String(), nil, []chatrepo.HistoryImportMessage{{Message: spoofMsg}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertRepairedMessage(&spoofMsg, nil, 0, ""); err != nil {
		t.Fatal(err)
	}
	wrongChatMsg := spoofMsg
	wrongChatMsg.ChatID = groupB.String()
	wrongChatMsg.From = waTypes.NewMetaAIJID.String()
	if _, err := store.ImportHistoryBatch(groupB.String(), nil, []chatrepo.HistoryImportMessage{{Message: wrongChatMsg}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertRepairedMessage(&wrongChatMsg, nil, 0, ""); err != nil {
		t.Fatal(err)
	}
	if m, _ := store.GetMessageByID("bot-group-ans"); m.Content != "group answer" {
		t.Fatalf("history/repair spoof overwrote bot-group-ans: %+v", m)
	}
	nonAIMsg := chatrepo.Message{
		ID: "plain-bot", ChatID: waTypes.MuseJID.String(), From: waTypes.MuseJID.String(), To: "me",
		Content: "overwrite plain", Timestamp: base + 950, Status: "received", Type: "text",
		Extra: &chatrepo.MessageExtra{AI: spoofAI},
	}
	if _, err := store.ImportHistoryBatch(waTypes.MuseJID.String(), nil, []chatrepo.HistoryImportMessage{{Message: nonAIMsg}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertRepairedMessage(&nonAIMsg, nil, 0, ""); err != nil {
		t.Fatal(err)
	}
	if m, _ := store.GetMessageByID("plain-bot"); m.Content != "keep plain" {
		t.Fatalf("history/repair overwrote non-AI row: %+v", m)
	}

	// 7. Older late answer in a bot chat (non-empty chatName) leaves chat preview alone.
	sendRichEdit(waTypes.MuseJID, waTypes.MuseJID, false, "m-new-env", "muse-new", waTypes.EditTypeLast, base+2000, "newest answer")
	sendRichEdit(waTypes.MuseJID, waTypes.MuseJID, false, "m-old-env", "muse-old", waTypes.EditTypeLast, base+1000, "late older answer")
	chats, err := store.GetChats()
	if err != nil {
		t.Fatal(err)
	}
	var foundMuse bool
	for _, c := range chats {
		if c.ID == waTypes.MuseJID.String() {
			foundMuse = true
			if c.LastMsg != "newest answer" || c.LastTime != base+2000 {
				t.Fatalf("late older bot answer replaced preview: lastMsg=%q lastTime=%d", c.LastMsg, c.LastTime)
			}
		}
	}
	if !foundMuse {
		t.Fatal("expected Muse chat in GetChats")
	}
}

func TestMuseAudioLiveHistoryAndRepair(t *testing.T) {
	store, err := chatrepo.NewMessageStore(filepath.Join(t.TempDir(), "audio.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := chatevent.NewWhatsAppEventHandler(nil, nil, nil)
	h.SetMessageStore(store)
	const hash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	envelope, _ := json.Marshal(map[string]any{"file_metadata": map[string]any{"sandbox://workspace/audio.mp3": map[string]any{"encrypted_media": map[string]any{
		"media_type": "audio", "mime_type": "audio/mpeg", "direct_path": "/v/sample", "file_length": 123, "media_key_b64": hash, "file_enc_sha256_b64": hash, "file_sha256_b64": hash,
	}}}})
	msg := richProto("Audio: Test")
	var root map[string]any
	if err := json.Unmarshal(msg.RichResponseMessage.UnifiedResponse.Data, &root); err != nil {
		t.Fatal(err)
	}
	root["passthrough_payload"] = map[string]string{"jarvis_envelope": string(envelope)}
	msg.RichResponseMessage.UnifiedResponse.Data, _ = json.Marshal(root)
	evt := &events.Message{Info: waTypes.MessageInfo{ID: "stream", Timestamp: time.Now(), MessageSource: waTypes.MessageSource{Chat: waTypes.MuseJID, Sender: waTypes.MuseJID}}, Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), Key: &waCommon.MessageKey{ID: proto.String("target")}, EditedMessage: msg}}}
	want := histservice.OnDemandMediaURL(waTypes.MuseJID.String(), "target")
	item, err := histservice.ProjectHistoricalItem(evt, waTypes.MuseJID.String())
	if err != nil || item == nil || item.Message.Extra.AI.AudioURL != want {
		t.Fatal("missing history audio", err)
	}
	h.HandleEvent(evt)
	stored, err := store.GetMessageByID("target")
	if err != nil || stored.Extra.AI.AudioURL != want {
		t.Fatal("missing live audio", err)
	}
	stored.Extra.AI.AudioURL = ""
	if err := store.UpdateMessageContentAndExtra("target", "old fallback", stored.Extra); err != nil {
		t.Fatal(err)
	}
	n, jobs, err := chatevent.RepairJarvisMediaRows(store)
	if err != nil || n != 1 || len(jobs) != 0 {
		t.Fatalf("repair count=%d jobs=%d err=%v", n, len(jobs), err)
	}
	stored, err = store.GetMessageByID("target")
	if err != nil || stored.Extra.AI.AudioURL != want || stored.Content != "Audio: Test" {
		t.Fatal("missing repaired audio", err)
	}
}
