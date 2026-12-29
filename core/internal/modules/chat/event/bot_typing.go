package event

import (
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
)

const (
	defaultBotTypingRenew     = 4 * time.Second
	defaultBotTypingMaxWait   = 120 * time.Second
	defaultBotTypingRealGrace = 6 * time.Second
	defaultBotTypingMaxMsgAge = 30 * time.Second
)

type botTypingKey struct {
	chatID string
	sender string
}

type botTypingEntry struct {
	chatID     string
	sender     string
	senderName string
	startedAt  time.Time
	lastMsgID  string
	realActive bool
	realUntil  time.Time
	timer      *time.Timer
	gen        uint64
}

// BotTypingOptions configures a BotTypingTracker. Zero values use defaults.
type BotTypingOptions struct {
	Now           func() time.Time
	RenewInterval time.Duration
	MaxWait       time.Duration
	RealGrace     time.Duration
	MaxMessageAge time.Duration
	Emit          func(chatID, sender, senderName, state, media string)
}

// BotTypingTracker emits synthetic chat_presence ("composing"/"paused") events
// while waiting for a WhatsApp AI assistant (Muse, Meta AI) to answer.
//
// Lock ordering invariant: whenever both mutexes are held, emitMu is acquired
// before mu so composing/paused emissions stay strictly ordered relative to
// Start, Stop, StopAll, and timer renewals.
type BotTypingTracker struct {
	emitMu        sync.Mutex
	mu            sync.Mutex
	now           func() time.Time
	renewInterval time.Duration
	maxWait       time.Duration
	realGrace     time.Duration
	maxMessageAge time.Duration
	emit          func(chatID, sender, senderName, state, media string)
	entries       map[botTypingKey]*botTypingEntry
	nextGen       uint64
	closed        bool
}

// NewBotTypingTracker constructs a BotTypingTracker with sensible defaults.
func NewBotTypingTracker(opts BotTypingOptions) *BotTypingTracker {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	renew := opts.RenewInterval
	if renew <= 0 {
		renew = defaultBotTypingRenew
	}
	maxWait := opts.MaxWait
	if maxWait <= 0 {
		maxWait = defaultBotTypingMaxWait
	}
	realGrace := opts.RealGrace
	if realGrace <= 0 {
		realGrace = defaultBotTypingRealGrace
	}
	maxAge := opts.MaxMessageAge
	if maxAge <= 0 {
		maxAge = defaultBotTypingMaxMsgAge
	}
	emitFn := opts.Emit
	if emitFn == nil {
		emitFn = func(string, string, string, string, string) {}
	}
	return &BotTypingTracker{
		now:           nowFn,
		renewInterval: renew,
		maxWait:       maxWait,
		realGrace:     realGrace,
		maxMessageAge: maxAge,
		emit:          emitFn,
		entries:       make(map[botTypingKey]*botTypingEntry),
	}
}

// Start begins or restarts a typing wait for (chatID, sender). Calling Start
// again with the same non-empty msgID is a no-op so dual notifications for the
// same outgoing message do not emit twice.
func (t *BotTypingTracker) Start(chatID, sender, senderName, msgID string) {
	if chatID == "" || sender == "" {
		return
	}
	key := botTypingKey{chatID: chatID, sender: sender}

	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	if prev, ok := t.entries[key]; ok {
		if msgID != "" && prev.lastMsgID == msgID {
			t.mu.Unlock()
			return
		}
		if prev.timer != nil {
			prev.timer.Stop()
		}
	}
	gen := t.nextGen
	t.nextGen++
	delay := t.renewInterval
	if t.maxWait < delay {
		delay = t.maxWait
	}
	entry := &botTypingEntry{
		chatID:     chatID,
		sender:     sender,
		senderName: senderName,
		startedAt:  t.now(),
		lastMsgID:  msgID,
		gen:        gen,
	}
	entry.timer = time.AfterFunc(delay, func() { t.onTick(key, gen) })
	t.entries[key] = entry
	t.mu.Unlock()

	t.emit(chatID, sender, senderName, "composing", "text")
}

func (t *BotTypingTracker) onTick(key botTypingKey, gen uint64) {
	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	entry, ok := t.entries[key]
	if !ok || entry.gen != gen || t.closed {
		t.mu.Unlock()
		return
	}
	now := t.now()
	elapsed := now.Sub(entry.startedAt)
	if elapsed >= t.maxWait {
		delete(t.entries, key)
		if entry.timer != nil {
			entry.timer.Stop()
		}
		shouldPause := !(entry.realActive && now.Before(entry.realUntil))
		chatID, sender, senderName := entry.chatID, entry.sender, entry.senderName
		t.mu.Unlock()
		if shouldPause {
			t.emit(chatID, sender, senderName, "paused", "text")
		}
		return
	}

	delay := t.renewInterval
	if remaining := t.maxWait - elapsed; remaining < delay {
		delay = remaining
	}
	entry.timer = time.AfterFunc(delay, func() { t.onTick(key, gen) })
	shouldEmit := !(entry.realActive && now.Before(entry.realUntil))
	chatID, sender, senderName := entry.chatID, entry.sender, entry.senderName
	t.mu.Unlock()

	if shouldEmit {
		t.emit(chatID, sender, senderName, "composing", "text")
	}
}

// findKeyLocked resolves exact (chatID, sender) or a matching bot kind inside
// the same chat (for example legacy vs @bot Meta AI JIDs in a group).
func (t *BotTypingTracker) findKeyLocked(chatID, sender string) (botTypingKey, *botTypingEntry, bool) {
	exact := botTypingKey{chatID: chatID, sender: sender}
	if e, ok := t.entries[exact]; ok {
		return exact, e, true
	}
	wantKind := chatmodel.BotKind(sender)
	if wantKind == "" {
		return botTypingKey{}, nil, false
	}
	for k, e := range t.entries {
		if k.chatID == chatID && chatmodel.BotKind(k.sender) == wantKind {
			return k, e, true
		}
	}
	return botTypingKey{}, nil, false
}

// Stop ends any active wait for (chatID, sender) and emits "paused".
func (t *BotTypingTracker) Stop(chatID, sender string) {
	if chatID == "" || sender == "" {
		return
	}
	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	key, entry, ok := t.findKeyLocked(chatID, sender)
	if !ok {
		t.mu.Unlock()
		return
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	delete(t.entries, key)
	outChat, outSender, outName := entry.chatID, entry.sender, entry.senderName
	t.mu.Unlock()

	t.emit(outChat, outSender, outName, "paused", "text")
}

// ObserveRealPresence lets a real <chatstate> from the bot take priority over
// synthetic renewals. A real "composing" suppresses synthetic renewals while it
// is fresh; a real "paused" ends the wait without emitting a duplicate "paused".
func (t *BotTypingTracker) ObserveRealPresence(chatID, sender string, composing bool) {
	if chatID == "" || sender == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	key, entry, ok := t.findKeyLocked(chatID, sender)
	if !ok {
		return
	}
	if composing {
		entry.realActive = true
		entry.realUntil = t.now().Add(t.realGrace)
		return
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	delete(t.entries, key)
}

// Elapsed reports how long (chatID, sender) has been waiting, if active.
func (t *BotTypingTracker) Elapsed(chatID, sender string) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, entry, ok := t.findKeyLocked(chatID, sender)
	if !ok {
		return 0, false
	}
	return t.now().Sub(entry.startedAt), true
}

// StopAll cancels all active timers and emits "paused" for each active wait.
// Used on disconnect, logout, and account switch.
func (t *BotTypingTracker) StopAll() {
	t.stopAll(false)
}

// Shutdown permanently stops the tracker and emits "paused" for active waits.
func (t *BotTypingTracker) Shutdown() {
	t.stopAll(true)
}

func (t *BotTypingTracker) stopAll(closeTracker bool) {
	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	if closeTracker {
		t.closed = true
	}
	var toPause []botTypingEntry
	for _, entry := range t.entries {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		toPause = append(toPause, *entry)
	}
	t.entries = make(map[botTypingKey]*botTypingEntry)
	t.mu.Unlock()

	for _, entry := range toPause {
		t.emit(entry.chatID, entry.sender, entry.senderName, "paused", "text")
	}
}

func (t *BotTypingTracker) isFreshMessage(timestampMs int64) bool {
	if timestampMs <= 0 {
		return false
	}
	return t.now().Sub(time.UnixMilli(timestampMs)) <= t.maxMessageAge
}

// SetBotTypingTracker installs a custom tracker (used by tests).
func (h *WhatsAppEventHandler) SetBotTypingTracker(t *BotTypingTracker) {
	h.botTypingMu.Lock()
	defer h.botTypingMu.Unlock()
	h.botTyping = t
}

func (h *WhatsAppEventHandler) botTypingTracker() *BotTypingTracker {
	h.botTypingMu.Lock()
	defer h.botTypingMu.Unlock()
	if h.botTyping == nil {
		h.botTyping = NewBotTypingTracker(BotTypingOptions{
			Emit: h.broadcastChatPresence,
		})
	}
	return h.botTyping
}

func (h *WhatsAppEventHandler) broadcastChatPresence(chatID, sender, senderName, state, media string) {
	if h.httpServer == nil {
		return
	}
	h.httpServer.BroadcastMessage("chat_presence", map[string]interface{}{
		"chatId":     chatID,
		"sender":     sender,
		"senderName": senderName,
		"state":      state,
		"media":      media,
	})
}

func (h *WhatsAppEventHandler) resolvePresenceIdentity(rawChatID, rawSender string) (chatID, sender, senderName string) {
	chatID = strings.TrimSpace(rawChatID)
	sender = strings.TrimSpace(rawSender)
	if parsed, err := types.ParseJID(chatID); err == nil && !parsed.IsEmpty() {
		chatID = parsed.ToNonAD().String()
	}
	if parsed, err := types.ParseJID(sender); err == nil && !parsed.IsEmpty() {
		sender = parsed.ToNonAD().String()
	}
	if h.msgStore != nil {
		if chatID != "" {
			chatID = h.msgStore.ResolveChatID(chatID)
		}
		if sender != "" {
			sender = h.msgStore.ResolveChatID(sender)
		}
	}
	// The app's own LID table can lag behind WhatsApp's; its store is authoritative.
	chatID = h.lidToPhone(chatID)
	sender = h.lidToPhone(sender)
	if botName := chatmodel.BotDisplayName(sender); botName != "" {
		senderName = h.botDisplayNameOrCustom(sender, botName)
	} else if h.msgStore != nil && sender != "" {
		senderName, _ = h.msgStore.GetContactName(sender)
	}
	return chatID, sender, senderName
}

// ObserveOutgoing starts bot typing indicators when a fresh outgoing message
// from us (app or phone) is sent to a bot DM, mentions an inline bot in a
// group, or replies to a bot's message in a group.
func (h *WhatsAppEventHandler) ObserveOutgoing(msg *chatrepo.Message) {
	if msg == nil || msg.From != "me" || msg.Status == "failed" {
		return
	}
	tracker := h.botTypingTracker()
	if !tracker.isFreshMessage(msg.Timestamp) {
		return
	}
	chatID, _, _ := h.resolvePresenceIdentity(msg.ChatID, "")
	if chatID == "" {
		return
	}

	// 1. Direct message to a bot chat.
	if chatmodel.IsBotJID(chatID) {
		resolvedChat, resolvedSender, senderName := h.resolvePresenceIdentity(chatID, chatID)
		tracker.Start(resolvedChat, resolvedSender, senderName, msg.ID)
		return
	}

	// 2. Group chat: inline bot mention or reply to a bot's message.
	if !strings.HasSuffix(chatID, "@g.us") {
		return
	}
	targets := make(map[string]struct{})
	if msg.Extra != nil && len(msg.Extra.Mentions) > 0 {
		inlineBots := chatmodel.InlineMentionBots()
		for _, rawMention := range msg.Extra.Mentions {
			kind := chatmodel.BotKind(rawMention)
			if kind == "" {
				continue
			}
			for _, bot := range inlineBots {
				if bot.Bot == kind {
					targets[bot.JID] = struct{}{}
				}
			}
		}
	}
	if msg.ReplyToID != "" && h.msgStore != nil {
		if orig, err := h.msgStore.GetMessageByID(msg.ReplyToID); err == nil && orig != nil {
			origChat, origSender, _ := h.resolvePresenceIdentity(orig.ChatID, orig.From)
			if origChat == chatID && chatmodel.BotKind(origSender) != "" {
				targets[origSender] = struct{}{}
			}
		}
	}
	for botJID := range targets {
		resolvedChat, resolvedSender, senderName := h.resolvePresenceIdentity(chatID, botJID)
		tracker.Start(resolvedChat, resolvedSender, senderName, msg.ID)
	}
}

func (h *WhatsAppEventHandler) stopBotTypingFor(rawChatID, rawSender string) {
	chatID, sender, _ := h.resolvePresenceIdentity(rawChatID, rawSender)
	h.botTypingTracker().Stop(chatID, sender)
}

// StopBotTyping clears all active synthetic bot typing waits.
func (h *WhatsAppEventHandler) StopBotTyping() {
	h.botTypingMu.Lock()
	t := h.botTyping
	h.botTypingMu.Unlock()
	if t != nil {
		t.StopAll()
	}
}

// ShutdownBotTyping permanently stops synthetic bot typing timers on exit.
func (h *WhatsAppEventHandler) ShutdownBotTyping() {
	h.botTypingMu.Lock()
	t := h.botTyping
	h.botTypingMu.Unlock()
	if t != nil {
		t.Shutdown()
	}
}
