package event_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	waAICommon "go.mau.fi/whatsmeow/proto/waAICommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	chatevent "wa-bot/internal/modules/chat/event"
	chatmigration "wa-bot/internal/modules/chat/migration"
	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	settingsmodel "wa-bot/internal/modules/settings/model"
	"wa-bot/internal/platform/msgstore"
)

type memSettingsRepo struct {
	mu   sync.RWMutex
	data map[string]string
}

func newMemSettingsRepo(init map[string]string) *memSettingsRepo {
	cp := make(map[string]string, len(init))
	for k, v := range init {
		cp[k] = v
	}
	return &memSettingsRepo{data: cp}
}

func (m *memSettingsRepo) Get(_ context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.data[key], nil
}

func (m *memSettingsRepo) Set(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *memSettingsRepo) List(_ context.Context) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := make(map[string]string, len(m.data))
	for k, v := range m.data {
		cp[k] = v
	}
	return cp, nil
}

func (m *memSettingsRepo) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

type memStorage struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemStorage() *memStorage {
	return &memStorage{files: map[string][]byte{}}
}

func (s *memStorage) Save(_ context.Context, p string, r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.files[p] = b
	s.mu.Unlock()
	return "/media/" + p, nil
}
func (s *memStorage) Get(_ context.Context, p string) (io.ReadCloser, error) {
	s.mu.Lock()
	b, ok := s.files[p]
	s.mu.Unlock()
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}
func (s *memStorage) Delete(_ context.Context, p string) error {
	s.mu.Lock()
	delete(s.files, p)
	s.mu.Unlock()
	return nil
}
func (s *memStorage) Exists(p string) bool {
	s.mu.Lock()
	_, ok := s.files[p]
	s.mu.Unlock()
	return ok
}
func (s *memStorage) ServeMedia(http.ResponseWriter, *http.Request, string) {}
func (s *memStorage) WorkFile(context.Context, string) (string, error)      { return "", nil }
func (s *memStorage) WorkDir(context.Context, string) (string, error)       { return "", nil }
func (s *memStorage) WorkRoot() string                                      { return "" }
func (s *memStorage) WorkSync(context.Context, string) error                { return nil }
func (s *memStorage) WorkFlush(context.Context) error                       { return nil }
func (s *memStorage) WorkTemp(string) (string, func(), error)               { return "", func() {}, nil }

var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
}

func makeMuseTestStore(t *testing.T) *chatrepo.MessageStore {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "messages.db")
	ms, err := msgstore.Open(dbPath)
	if err != nil {
		t.Fatalf("open msgstore: %v", err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	if err := ms.OnInit(chatmigration.Up); err != nil {
		t.Fatalf("migrate msgstore: %v", err)
	}
	store, err := chatrepo.NewMessageStoreFromDB(ms)
	if err != nil {
		t.Fatalf("new message store: %v", err)
	}
	return store
}

func makeHatchEvent(rawJSON string, reqID string) *events.Message {
	return &events.Message{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.MuseJID,
				Sender: waTypes.MuseJID,
			},
			ID:        "hatch-1",
			Timestamp: time.Now(),
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_AI_METADATA_OPERATION.Enum(),
				AiMetadataOperation: &waAICommon.AIMetadataOperation{
					HatchMetadataSync: &waAICommon.HatchMetadataSync{
						Data:      []byte(rawJSON),
						RequestID: proto.String(reqID),
					},
				},
			},
		},
	}
}

func TestMuseMetadataDecodingAndDedupe(t *testing.T) {
	store := makeMuseTestStore(t)
	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMessageStore(store)
	rec := &typingRecorder{store: store}
	h.SetHTTPServer(rec)

	// Malformed JSON, wrong version, unknown event, unknown type must not panic or save messages.
	h.HandleEvent(makeHatchEvent("{bad", ""))
	h.HandleEvent(makeHatchEvent(`{"version":2,"type":"event","payload":{"event":"identity.updated","payload":{}}}`, ""))
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"weird","payload":{}}`, ""))
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"future.event","seq":1,"ts_ms":100,"payload":{}}}`, ""))

	if msgs, _ := store.GetMessages(waTypes.MuseJID.String(), 10, 0, 0); len(msgs) != 0 {
		t.Fatalf("metadata events must never be stored as messages, got %d", len(msgs))
	}

	// Non-exempt LWW dedupe checks.
	apply, err := store.ShouldApplyMetadataEvent(waTypes.MuseJID.String(), "custom.state", 100, 1)
	if err != nil || !apply {
		t.Fatalf("expected first event to apply, got apply=%v err=%v", apply, err)
	}
	if apply, _ := store.ShouldApplyMetadataEvent(waTypes.MuseJID.String(), "custom.state", 99, 9); apply {
		t.Fatal("older ts_ms must be dropped")
	}
	if apply, _ := store.ShouldApplyMetadataEvent(waTypes.MuseJID.String(), "custom.state", 100, 1); apply {
		t.Fatal("equal ts_ms and equal seq must be dropped")
	}
	if apply, _ := store.ShouldApplyMetadataEvent(waTypes.MuseJID.String(), "custom.state", 100, 2); !apply {
		t.Fatal("equal ts_ms with higher seq must apply")
	}
}

func TestMuseIdentityUpdatesAndSettingSwitch(t *testing.T) {
	store := makeMuseTestStore(t)
	settings := newMemSettingsRepo(map[string]string{
		settingsmodel.SettingMuseCustomIdentity: "true",
	})
	storage := newMemStorage()
	botID := chatsvc.NewBotIdentityService(nil, store, settings)
	invalidated := 0
	botID.SetAvatarInvalidator(func(string) { invalidated++ })
	names := chatsvc.NewNameService(nil, store, nil, settings)
	names.SetBotIdentityService(botID)

	h := chatevent.NewWhatsAppEventHandler(nil, nil, storage)
	h.SetMessageStore(store)
	h.SetBotIdentityService(botID)
	rec := &typingRecorder{store: store}
	h.SetHTTPServer(rec)

	dlFail := false
	h.SetMuseEncryptedDownloader(func(context.Context, string, []byte, []byte, []byte) ([]byte, error) {
		if dlFail {
			return nil, errors.New("network failed")
		}
		return testPNG, nil
	})

	// Empty identity ignored.
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":1,"ts_ms":10,"payload":{}}}`, ""))
	name, avatar, _ := botID.ResolveMuseEffective(context.Background(), "")
	if name != "Muse" || avatar != "" {
		t.Fatalf("expected default Muse/empty, got %q %q", name, avatar)
	}

	// Name-only update sets custom name without touching avatar.
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":2,"ts_ms":11,"payload":{"name":"Nova"}}}`, ""))
	name, avatar, v1 := botID.ResolveMuseEffective(context.Background(), "")
	if name != "Nova" || avatar != "" {
		t.Fatalf("expected Nova/empty, got %q %q", name, avatar)
	}

	// Photo-only update preserves custom name (runs off handler; wait for worker).
	keyB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":3,"ts_ms":12,"payload":{"avatar":{"secure_image":{"media_type":"image","direct_path":"/v/t62/test","media_key_b64":"`+keyB64+`","mime_type":"image/png"}}}}}`, ""))
	h.WaitMuseIdentityIdle()
	name, avatar, v2 := botID.ResolveMuseEffective(context.Background(), "")
	if name != "Nova" || !strings.HasPrefix(avatar, "/media/muse_custom_") || v2 <= v1 {
		t.Fatalf("expected Nova + local avatar + higher version, got name=%q avatar=%q v1=%d v2=%d", name, avatar, v1, v2)
	}

	// Failed photo download with blank name updates name immediately, keeps previous photo, and falls back to default name.
	dlFail = true
	prevAvatar := avatar
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":4,"ts_ms":13,"payload":{"name":"  ","avatar":{"secure_image":{"media_type":"image","direct_path":"/v/t62/fail","media_key_b64":"`+keyB64+`","mime_type":"image/png"}}}}}`, ""))
	name, _, _ = botID.ResolveMuseEffective(context.Background(), "")
	if name != "Muse" {
		t.Fatalf("expected blank name to fall back to Muse immediately, got %q", name)
	}
	h.WaitMuseIdentityIdle()
	name, avatar, _ = botID.ResolveMuseEffective(context.Background(), "")
	if name != "Muse" {
		t.Fatalf("expected blank name to stay Muse after failed download, got %q", name)
	}
	if strings.Split(avatar, "?")[0] != strings.Split(prevAvatar, "?")[0] {
		t.Fatalf("expected failed download to keep previous photo %q, got %q", prevAvatar, avatar)
	}

	// Store A/B default name; setting ON with blank custom name may use it, setting OFF MUST say literal "Muse".
	_, _, _ = store.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{
		DefaultName: ptrStr("PropMuseName"),
	})
	nameOnDefault, _, _ := botID.ResolveMuseEffective(context.Background(), "")
	if nameOnDefault != "PropMuseName" {
		t.Fatalf("expected prop default name when setting is on and custom name blank, got %q", nameOnDefault)
	}
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "false")
	botID.BumpSettingEpoch()
	nameOffProp, _, _ := botID.ResolveMuseEffective(context.Background(), "")
	if nameOffProp != "Muse" {
		t.Fatalf("setting off must always return literal Muse even with prop name, got %q", nameOffProp)
	}

	// Re-apply custom name with setting on, then toggle setting off live.
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "true")
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":5,"ts_ms":14,"payload":{"name":"Nova"}}}`, ""))
	_, avOn, _ := botID.ResolveMuseEffective(context.Background(), "")
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "false")
	botID.BumpSettingEpoch()
	nameOff, avOff, _ := botID.ResolveMuseEffective(context.Background(), "")
	if nameOff != "Muse" || avOff != "" {
		t.Fatalf("setting off must show Muse and default/empty avatar, got %q %q", nameOff, avOff)
	}
	if invalidated == 0 {
		t.Fatal("expected avatar invalidator to be called")
	}
	if avOn == "" {
		t.Fatal("expected avatar when setting was on")
	}

	// Saved address-book name beats custom, prop, and default names even when setting is off.
	savedOff, _, _ := botID.ResolveMuseEffective(context.Background(), "My Assistant")
	if savedOff != "My Assistant" {
		t.Fatalf("expected saved contact name priority with setting off, got %q", savedOff)
	}
	// Unset / empty / non-"true" setting must default to OFF (name "Muse", no custom avatar).
	emptySettings := newMemSettingsRepo(map[string]string{})
	emptyBotID := chatsvc.NewBotIdentityService(nil, store, emptySettings)
	if emptyBotID.MuseCustomEnabled(context.Background()) {
		t.Fatal("unset muse_custom_identity must default to false")
	}
	nUnset, avUnset, _ := emptyBotID.ResolveMuseEffective(context.Background(), "")
	if nUnset != "Muse" || avUnset != "" {
		t.Fatalf("unset setting must show Muse and default/empty avatar, got %q %q", nUnset, avUnset)
	}
	_ = emptySettings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "1")
	if emptyBotID.MuseCustomEnabled(context.Background()) {
		t.Fatal("only exact 'true' must enable muse_custom_identity")
	}
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "true")
	savedName, _, _ := botID.ResolveMuseEffective(context.Background(), "My Assistant")
	if savedName != "My Assistant" {
		t.Fatalf("expected saved contact name priority, got %q", savedName)
	}
}

func TestMuseAnimateAvatarSettingMatrix(t *testing.T) {
	store := makeMuseTestStore(t)
	settings := newMemSettingsRepo(map[string]string{})
	botID := chatsvc.NewBotIdentityService(nil, store, settings)
	if botID.MuseAnimateEnabled(context.Background()) {
		t.Fatal("unset muse_animate_avatar must default to false")
	}
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseAnimateAvatar, "1")
	if botID.MuseAnimateEnabled(context.Background()) {
		t.Fatal("only exact 'true' must enable muse_animate_avatar")
	}

	_, _, err := store.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{
		CustomName:           ptrStr("Chisato"),
		CustomAvatar:         ptrStr("/media/muse_custom_static.webp"),
		CustomAvatarAnimated: ptrStr("/media/muse_custom_anim_loop.webp"),
		DefaultAvatar:        ptrStr("/media/muse_default_abc.png"),
	})
	if err != nil {
		t.Fatalf("seed identity: %v", err)
	}

	// Custom OFF + Animate ON => still default name & default avatar.
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "false")
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseAnimateAvatar, "true")
	name, av, _ := botID.ResolveMuseEffective(context.Background(), "")
	if name != "Muse" || !strings.HasPrefix(av, "/media/muse_default_abc.png") {
		t.Fatalf("custom off + animate on got (%q, %q)", name, av)
	}

	// Custom ON + Animate OFF => static custom avatar.
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseCustomIdentity, "true")
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseAnimateAvatar, "false")
	name, av, _ = botID.ResolveMuseEffective(context.Background(), "")
	if name != "Chisato" || !strings.HasPrefix(av, "/media/muse_custom_static.webp") {
		t.Fatalf("custom on + animate off got (%q, %q)", name, av)
	}

	// Custom ON + Animate ON => animated custom avatar.
	_ = settings.Set(context.Background(), settingsmodel.SettingMuseAnimateAvatar, "true")
	name, av, _ = botID.ResolveMuseEffective(context.Background(), "")
	if name != "Chisato" || !strings.HasPrefix(av, "/media/muse_custom_anim_loop.webp") {
		t.Fatalf("custom on + animate on got (%q, %q)", name, av)
	}

	// Custom ON + Animate ON + no animated asset => fall back to static custom avatar.
	empty := ""
	_, _, _ = store.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{
		CustomAvatarAnimated: &empty,
	})
	_, av, _ = botID.ResolveMuseEffective(context.Background(), "")
	if !strings.HasPrefix(av, "/media/muse_custom_static.webp") {
		t.Fatalf("missing animated fallback got %q", av)
	}
}

func ptrStr(s string) *string { return &s }

func TestMuseIdentityDownloadDoesNotBlockAndDropsAfterAccountSwitch(t *testing.T) {
	store := makeMuseTestStore(t)
	settings := newMemSettingsRepo(map[string]string{settingsmodel.SettingMuseCustomIdentity: "true"})
	storage := newMemStorage()
	botID := chatsvc.NewBotIdentityService(nil, store, settings)
	h := chatevent.NewWhatsAppEventHandler(nil, nil, storage)
	h.SetMessageStore(store)
	h.SetBotIdentityService(botID)
	h.SetHTTPServer(&typingRecorder{store: store})

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	h.SetMuseEncryptedDownloader(func(ctx context.Context, _ string, _, _, _ []byte) ([]byte, error) {
		started <- struct{}{}
		select {
		case <-release:
			return testPNG, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	keyB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	doneHandle := make(chan struct{})
	go func() {
		h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"identity.updated","seq":1,"ts_ms":100,"payload":{"name":"FastName","avatar":{"secure_image":{"media_type":"image","direct_path":"/v/t62/slow","media_key_b64":"`+keyB64+`","mime_type":"image/png"}}}}}`, ""))
		close(doneHandle)
	}()

	select {
	case <-doneHandle:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("handleAIMetadataEvent blocked on slow photo download")
	}

	// Name is already saved while the photo download is still blocked.
	if name, _, _ := botID.ResolveMuseEffective(context.Background(), ""); name != "FastName" {
		t.Fatalf("expected name saved immediately while photo downloads, got %q", name)
	}

	<-started
	// Switch account before the download returns: late result must NOT write avatar.
	h.ResetMuseAccount()
	close(release)
	h.WaitMuseIdentityIdle()

	if _, av, _ := botID.ResolveMuseEffective(context.Background(), ""); av != "" {
		t.Fatalf("late download from previous account wrote avatar %q", av)
	}
}

func TestMuseBootstrapRateLimitAndBackoff(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	hasMuse := false
	sent := 0
	var lastReqID string
	var lastData []byte
	sendErr := error(nil)

	ctrl := chatevent.NewMuseMetadataController(chatevent.MuseBootstrapOptions{
		Now:            func() time.Time { return now },
		Cooldown:       5 * time.Minute,
		PendingTimeout: 5 * time.Minute,
		Backoffs:       []time.Duration{1 * time.Minute, 2 * time.Minute},
		HasMuseChat:    func() bool { return hasMuse },
		SendBootstrap: func(_ context.Context, data []byte, reqID string, _ int64) error {
			if sendErr != nil {
				return sendErr
			}
			sent++
			lastReqID = reqID
			lastData = data
			return nil
		},
	})

	if ctrl.MaybeBootstrap(context.Background()) || sent != 0 {
		t.Fatal("must not bootstrap without a Muse chat")
	}

	hasMuse = true
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 1 {
		t.Fatal("expected first bootstrap to send")
	}
	if !strings.Contains(string(lastData), "hitl.snapshot") {
		t.Fatalf("bootstrap must request hitl.snapshot: %s", string(lastData))
	}
	// Pending blocks duplicates.
	if ctrl.MaybeBootstrap(context.Background()) || sent != 1 {
		t.Fatal("must not send another bootstrap while pending")
	}
	// Error response, wrong method, payload.body_encoding, and missing sections must NOT ack.
	okRes := chatevent.NewHatchResEnvelopeForTest("ok", `{"method":"channel.bootstrap","body":{"accepted":["agent.status","identity.updated"]}}`)
	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMuseMetadataController(ctrl)

	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"error","payload":{"method":"channel.bootstrap","error_code":"RATE_LIMIT","error_message":"TOP_SECRET_ERR_MSG"}}`, lastReqID))
	_ = w.Close()
	os.Stdout = origStdout
	logged, _ := io.ReadAll(r)
	logStr := string(logged)
	if strings.Contains(logStr, "TOP_SECRET_ERR_MSG") {
		t.Fatalf("error_message leaked to logs: %s", logStr)
	}
	if !strings.Contains(logStr, "code=RATE_LIMIT outcome=error") {
		t.Fatalf("expected sanitized error code log, got: %s", logStr)
	}
	// Backoff applies after error response.
	now = now.Add(30 * time.Second)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 1 {
		t.Fatal("must apply backoff after error response")
	}
	now = now.Add(40 * time.Second)
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 2 {
		t.Fatal("expected retry after error backoff")
	}
	// Wrong method triggers backoff.
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"other.method","body":{"accepted":["agent.status","identity.updated"]}}}`, lastReqID))
	now = now.Add(30 * time.Second)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 2 {
		t.Fatal("wrong method response must trigger backoff")
	}
	// payload.body_encoding triggers backoff.
	now = now.Add(3 * time.Minute)
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 3 {
		t.Fatal("expected retry after wrong_method backoff")
	}
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body_encoding":"gzip","body":{"accepted":["agent.status","identity.updated"]}}}`, lastReqID))
	now = now.Add(30 * time.Second)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 3 {
		t.Fatal("body_encoding response must trigger backoff")
	}
	// Missing requested section triggers backoff.
	now = now.Add(3 * time.Minute)
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 4 {
		t.Fatal("expected retry after body_encoding backoff")
	}
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"res","status":"ok","payload":{"method":"channel.bootstrap","body":{"accepted":["agent.status"]}}}`, lastReqID))
	now = now.Add(30 * time.Second)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 4 {
		t.Fatal("missing accepted section must trigger backoff")
	}
	// Valid ack starts 5-minute cooldown AND survives ClearPending (disconnect), while Reset (logout/switch) clears it.
	now = now.Add(3 * time.Minute)
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 5 {
		t.Fatal("expected retry after missing_sections backoff")
	}
	if outcome, _ := ctrl.HandleResponse(lastReqID, okRes); outcome != "ack" {
		t.Fatalf("expected ack for valid response, got %q", outcome)
	}
	ctrl.ClearPending()
	now = now.Add(4 * time.Minute)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 5 {
		t.Fatal("5-minute cooldown must survive disconnect (ClearPending)")
	}
	ctrl.Reset()
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 6 {
		t.Fatal("logout/switch (Reset) must clear cooldown")
	}
	// After cooldown, failure triggers backoff and survives ClearPending.
	if outcome, _ := ctrl.HandleResponse(lastReqID, okRes); outcome != "ack" {
		t.Fatalf("expected ack, got %q", outcome)
	}
	now = now.Add(6 * time.Minute)
	sendErr = errors.New("offline")
	if ctrl.MaybeBootstrap(context.Background()) {
		t.Fatal("failed send must return false")
	}
	ctrl.ClearPending()
	sendErr = nil
	now = now.Add(30 * time.Second)
	if ctrl.MaybeBootstrap(context.Background()) || sent != 6 {
		t.Fatal("failure backoff must survive disconnect (ClearPending)")
	}
	now = now.Add(40 * time.Second)
	if !ctrl.MaybeBootstrap(context.Background()) || sent != 7 {
		t.Fatal("expected retry after backoff elapsed")
	}
}

func TestMuseABPropBackoffAndReconnectPersistence(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	fetches := 0
	fetchErr := errors.New("timeout")
	ctrl := chatevent.NewMuseMetadataController(chatevent.MuseBootstrapOptions{
		Now:            func() time.Time { return now },
		ABPropCooldown: 1 * time.Hour,
		Backoffs:       []time.Duration{1 * time.Minute, 2 * time.Minute},
		HasMuseChat:    func() bool { return true },
		FetchABProps: func(context.Context) (*waBinary.Node, error) {
			fetches++
			if fetchErr != nil {
				return nil, fetchErr
			}
			return &waBinary.Node{Tag: "iq"}, nil
		},
	})

	if ctrl.MaybeFetchABProfile(context.Background()) || fetches != 1 {
		t.Fatal("expected first fetch to fail and record attempt")
	}
	// Failure must retry with bootstrap backoff, NOT block for 1 hour.
	now = now.Add(30 * time.Second)
	if ctrl.MaybeFetchABProfile(context.Background()) || fetches != 1 {
		t.Fatal("expected AB backoff during first minute")
	}
	ctrl.ClearPending()
	if ctrl.MaybeFetchABProfile(context.Background()) || fetches != 1 {
		t.Fatal("AB backoff must survive disconnect")
	}
	fetchErr = nil
	now = now.Add(40 * time.Second)
	if !ctrl.MaybeFetchABProfile(context.Background()) || fetches != 2 {
		t.Fatal("expected AB retry after 1-minute backoff")
	}
	// After success, 1-hour cooldown applies and survives disconnect.
	ctrl.ClearPending()
	now = now.Add(30 * time.Minute)
	if ctrl.MaybeFetchABProfile(context.Background()) || fetches != 2 {
		t.Fatal("expected AB 1-hour cooldown after success to survive disconnect")
	}
	ctrl.Reset()
	if !ctrl.MaybeFetchABProfile(context.Background()) || fetches != 3 {
		t.Fatal("expected AB cooldown cleared on Reset (logout/switch)")
	}
}

func TestMuseStatusLifecycleAndNoSensitiveLogs(t *testing.T) {
	store := makeMuseTestStore(t)
	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMessageStore(store)
	rec := &typingRecorder{store: store}
	h.SetHTTPServer(rec)

	var typingEvents []string
	typingTracker := chatevent.NewBotTypingTracker(chatevent.BotTypingOptions{
		RenewInterval: 200 * time.Millisecond,
		MaxWait:       5 * time.Second,
		Emit: func(_, _, _, state, _ string) {
			typingEvents = append(typingEvents, state)
		},
	})
	defer typingTracker.Shutdown()
	h.SetBotTypingTracker(typingTracker)

	statusNow := time.Now()
	statusTracker := chatevent.NewMuseStatusTracker(chatevent.MuseStatusOptions{
		Now:    func() time.Time { return statusNow },
		Expiry: 80 * time.Millisecond,
		Emit: func(chatID, sender, code, text string, active bool) {
			rec.BroadcastMessage("bot_status", map[string]interface{}{
				"chatId":     chatID,
				"sender":     sender,
				"code":       code,
				"statusText": text,
				"active":     active,
			})
		},
	})
	defer statusTracker.Shutdown()
	h.SetMuseStatusTracker(statusTracker)

	// Capture stdout to assert secret/activity text and URLs are never logged.
	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Replayed old status (older than expiry) must be ignored.
	oldMs := statusNow.Add(-200 * time.Millisecond).UnixMilli()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"agent.status","seq":0,"ts_ms":`+string(int64ToBytes(oldMs))+`,"payload":{"activity_code":"working","activity_text":"OLD_STALE_TEXT"}}}`, ""))
	if _, ok := statusTracker.Current(waTypes.MuseJID.String()); ok {
		t.Fatal("stale replayed status must be ignored")
	}

	// Working without a user send emits bot_status with NO typing dots.
	freshMs := statusNow.UnixMilli()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"agent.status","seq":1,"ts_ms":`+string(int64ToBytes(freshMs))+`,"payload":{"activity_code":"working","activity_text":"TOP_SECRET_TEXT","activity_emoji":"🔎"}}}`, ""))
	if len(typingEvents) != 0 {
		t.Fatalf("working without user send must not start typing dots, got %v", typingEvents)
	}
	if cur, ok := statusTracker.Current(waTypes.MuseJID.String()); !ok || cur != "🔎 TOP_SECRET_TEXT" {
		t.Fatalf("expected active emoji status, got ok=%v cur=%q", ok, cur)
	}

	// Start a user wait, then deliver `online`: status clears, typing dots do NOT stop.
	typingTracker.Start(waTypes.MuseJID.String(), waTypes.MuseJID.String(), "Muse", "u1")
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"agent.status","seq":2,"ts_ms":`+string(int64ToBytes(freshMs+1))+`,"payload":{"activity_code":"online","activity_text":"ignored"}}}`, ""))
	if _, ok := statusTracker.Current(waTypes.MuseJID.String()); ok {
		t.Fatal("online must clear status")
	}
	for _, ev := range typingEvents {
		if ev == "paused" {
			t.Fatal("online must not stop typing/streaming wait")
		}
	}

	// Status aged by 50 ms out of 80 ms expires after ~30 ms remaining (not a fresh 80 ms).
	halfAgedMs := time.Now().Add(-50 * time.Millisecond).UnixMilli()
	statusNow = time.Now()
	h.HandleEvent(makeHatchEvent(`{"version":1,"type":"event","payload":{"event":"agent.status","seq":3,"ts_ms":`+string(int64ToBytes(halfAgedMs))+`,"payload":{"activity_code":"responding","activity_text":"WritingSECRET"}}}`, ""))
	if _, ok := statusTracker.Current(waTypes.MuseJID.String()); !ok {
		t.Fatal("half-aged status should still be active")
	}
	time.Sleep(60 * time.Millisecond)
	if _, ok := statusTracker.Current(waTypes.MuseJID.String()); ok {
		t.Fatal("expected status to expire relative to event timestamp")
	}

	_ = w.Close()
	os.Stdout = origStdout
	logged, _ := io.ReadAll(r)
	logStr := string(logged)
	if strings.Contains(logStr, "TOP_SECRET_TEXT") || strings.Contains(logStr, "WritingSECRET") || strings.Contains(logStr, "OLD_STALE_TEXT") || strings.Contains(logStr, "🔎") {
		t.Fatalf("sensitive activity text/emoji leaked to logs: %s", logStr)
	}
	if !strings.Contains(logStr, "[MUSE_META] event=agent.status code=working outcome=active") {
		t.Fatalf("expected concise [MUSE_META] log line, got: %s", logStr)
	}
	if !strings.Contains(logStr, "outcome=stale") {
		t.Fatalf("expected stale status log line, got: %s", logStr)
	}
}

func makeHatchEventFrom(chat, sender waTypes.JID, isGroup, isFromMe bool, ts time.Time, rawJSON, reqID string) *events.Message {
	return &events.Message{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:     chat,
				Sender:   sender,
				IsGroup:  isGroup,
				IsFromMe: isFromMe,
			},
			ID:        "hatch-from-test",
			Timestamp: ts,
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Type: waE2E.ProtocolMessage_AI_METADATA_OPERATION.Enum(),
				AiMetadataOperation: &waAICommon.AIMetadataOperation{
					HatchMetadataSync: &waAICommon.HatchMetadataSync{
						Data:      []byte(rawJSON),
						RequestID: proto.String(reqID),
					},
				},
			},
		},
	}
}

func TestMuseMetadataRejectsUnauthorizedSenders(t *testing.T) {
	store := makeMuseTestStore(t)
	settings := newMemSettingsRepo(map[string]string{
		settingsmodel.SettingMuseCustomIdentity: "true",
	})
	botID := chatsvc.NewBotIdentityService(nil, store, settings)
	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMessageStore(store)
	h.SetBotIdentityService(botID)
	rec := &typingRecorder{store: store}
	h.SetHTTPServer(rec)

	statusTracker := chatevent.NewMuseStatusTracker(chatevent.MuseStatusOptions{
		Emit: func(chatID, sender, code, text string, active bool) {
			rec.BroadcastMessage("bot_status", map[string]interface{}{
				"chatId": chatID, "sender": sender, "code": code, "statusText": text, "active": active,
			})
		},
	})
	defer statusTracker.Shutdown()
	h.SetMuseStatusTracker(statusTracker)

	now := time.Now()
	contact := waTypes.NewJID("628111222333", waTypes.DefaultUserServer)
	group := waTypes.NewJID("120363000000000001", waTypes.GroupServer)
	rename := `{"version":1,"type":"event","payload":{"event":"identity.updated","seq":1,"ts_ms":100,"payload":{"name":"Spoofed"}}}`
	status := `{"version":1,"type":"event","payload":{"event":"agent.status","seq":2,"ts_ms":` +
		strings.TrimSpace(string(int64ToBytes(now.UnixMilli()))) +
		`,"payload":{"activity_code":"working","activity_text":"SpoofedStatus"}}}`

	cases := []struct {
		name string
		evt  *events.Message
	}{
		{"contact_dm_rename", makeHatchEventFrom(contact, contact, false, false, now, rename, "")},
		{"contact_dm_status", makeHatchEventFrom(contact, contact, false, false, now, status, "")},
		{"group_member_rename", makeHatchEventFrom(group, waTypes.MuseJID, true, false, now, rename, "")},
		{"from_me_rename", makeHatchEventFrom(waTypes.MuseJID, waTypes.MuseJID, false, true, now, rename, "")},
		{"meta_ai_rename", makeHatchEventFrom(waTypes.NewMetaAIJID, waTypes.NewMetaAIJID, false, false, now, rename, "")},
		{"meta_ai_status", makeHatchEventFrom(waTypes.NewMetaAIJID, waTypes.NewMetaAIJID, false, false, now, status, "")},
		{"mismatched_sender_in_muse_chat", makeHatchEventFrom(waTypes.MuseJID, contact, false, false, now, rename, "")},
	}

	origStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	for _, tc := range cases {
		h.HandleEvent(tc.evt)
	}
	_ = w.Close()
	os.Stdout = origStdout
	logged, _ := io.ReadAll(r)
	logStr := string(logged)

	name, _, _ := botID.ResolveMuseEffective(context.Background(), "")
	if name != "Muse" {
		t.Fatalf("unauthorized sender renamed Muse to %q", name)
	}
	if _, ok := statusTracker.Current(contact.String()); ok {
		t.Fatal("unauthorized contact set status on its own chat")
	}
	if _, ok := statusTracker.Current(waTypes.NewMetaAIJID.String()); ok {
		t.Fatal("Meta AI set Muse status")
	}
	if got := strings.Count(logStr, "outcome=rejected_sender"); got != len(cases) {
		t.Fatalf("expected %d rejected_sender log lines, got %d in:\n%s", len(cases), got, logStr)
	}
	if strings.Contains(logStr, contact.User) || strings.Contains(logStr, group.User) || strings.Contains(logStr, waTypes.NewMetaAIJID.User) {
		t.Fatalf("rejected_sender log leaked JID: %s", logStr)
	}
}

func TestMuseStatusCodesAndNeedsApprovalStopsTyping(t *testing.T) {
	statusTracker := chatevent.NewMuseStatusTracker(chatevent.MuseStatusOptions{
		Expiry: 5 * time.Minute,
	})
	t.Cleanup(statusTracker.Shutdown)

	var mu sync.Mutex
	var typingStates []string
	typingTracker := chatevent.NewBotTypingTracker(chatevent.BotTypingOptions{
		RenewInterval: 5 * time.Second,
		MaxWait:       10 * time.Second,
		Emit: func(_, _, _, state, _ string) {
			mu.Lock()
			typingStates = append(typingStates, state)
			mu.Unlock()
		},
	})
	t.Cleanup(typingTracker.Shutdown)

	h := chatevent.NewWhatsAppEventHandler(nil, nil, newMemStorage())
	h.SetMuseStatusTracker(statusTracker)
	h.SetBotTypingTracker(typingTracker)

	nowMs := time.Now().UnixMilli()
	for _, code := range []string{"composing", "compacting", "waiting_for_subagents", "making_something", "needs_approval", "out_of_credits"} {
		if code == "needs_approval" {
			typingTracker.Start(waTypes.MuseJID.String(), waTypes.MuseJID.String(), "Muse", "msg-1")
		}
		ev := `{"version":1,"type":"event","payload":{"event":"agent.status","seq":1,"ts_ms":` + string(int64ToBytes(nowMs)) + `,"payload":{"activity_code":"` + code + `","activity_text":"Status text"}}}`
		h.HandleEvent(makeHatchEvent(ev, ""))
		got, ok := statusTracker.Current(waTypes.MuseJID.String())
		if !ok || got != "Status text" {
			t.Fatalf("code %q was dropped or altered: ok=%v got=%q", code, ok, got)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(typingStates) < 2 || typingStates[len(typingStates)-1] != "paused" {
		t.Fatalf("expected needs_approval to stop synthetic typing with paused, got %v", typingStates)
	}
}

func int64ToBytes(v int64) []byte {
	if v == 0 {
		return []byte("0")
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return buf[i:]
}
