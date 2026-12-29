package event

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	"wa-bot/internal/platform/whatsapp"
)

// Protocol notes live in docs/MUSE-PROTOCOL.md.
// Transport: protocolMessage.type = AI_METADATA_OPERATION with
// aiMetadataOperation.hatchMetadataSync = { data, requestID, timestampMS }.
// data is UTF-8 JSON with version == 1.
const (
	hatchVersion               = 1
	maxMuseAvatarBytes         = 5 << 20
	museBootstrapCooldown      = 5 * time.Minute
	museBootstrapPendingExpiry = 5 * time.Minute
	museABPropCode             = "26190"
	museABPropCooldown         = 1 * time.Hour
	defaultMuseStatusExpiry    = 5 * time.Minute
)

// MuseStatusOptions configures ephemeral Muse agent.status tracking.
type MuseStatusOptions struct {
	Now    func() time.Time
	Expiry time.Duration
	Emit   func(chatID, sender, code, text string, active bool)
}

type museStatusEntry struct {
	chatID    string
	sender    string
	code      string
	text      string
	updatedAt time.Time
	timer     *time.Timer
	gen       uint64
}

// MuseStatusTracker holds Muse's live agent.status text ([emoji ]text) with a
// 5-minute inactivity expiry. Known codes include: working, responding,
// composing, compacting, waiting_for_subagents, making_something,
// needs_approval, out_of_credits, and online. It is intentionally independent
// of BotTypingTracker:
//   - "online" clears the status line without stopping streamed text edits.
//   - "needs_approval" does not count as typing (stops synthetic typing dots).
//   - Other active codes keep typing dots visible if the user is waiting,
//     and display the status line without dots when no user send is active.
type MuseStatusTracker struct {
	emitMu  sync.Mutex
	mu      sync.Mutex
	now     func() time.Time
	expiry  time.Duration
	emit    func(chatID, sender, code, text string, active bool)
	entries map[string]*museStatusEntry
	nextGen uint64
	closed  bool
}

func NewMuseStatusTracker(opts MuseStatusOptions) *MuseStatusTracker {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	expiry := opts.Expiry
	if expiry <= 0 {
		expiry = defaultMuseStatusExpiry
	}
	emitFn := opts.Emit
	if emitFn == nil {
		emitFn = func(string, string, string, string, bool) {}
	}
	return &MuseStatusTracker{
		now:     nowFn,
		expiry:  expiry,
		emit:    emitFn,
		entries: make(map[string]*museStatusEntry),
	}
}

func formatMuseActivityLabel(emoji, text string) string {
	text = strings.TrimSpace(text)
	emoji = strings.TrimSpace(emoji)
	if text == "" {
		return ""
	}
	if emoji != "" {
		return emoji + " " + text
	}
	return text
}

// Apply processes an agent.status payload for chatID relative to eventTS so
// old events replayed after a reconnect are ignored or expire on time rather
// than lingering for a fresh 5 minutes. Returns "active", "cleared", "stale",
// or "noop". Never stops BotTypingTracker.
func (t *MuseStatusTracker) Apply(chatID, sender string, st hatchStatusPayload, eventTS time.Time) string {
	if chatID == "" {
		return "noop"
	}
	code := strings.TrimSpace(st.ActivityCode)
	label := formatMuseActivityLabel(st.ActivityEmoji, st.ActivityText)

	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return "noop"
	}
	if code == "" || strings.EqualFold(code, "online") || label == "" {
		prev, existed := t.entries[chatID]
		if !existed {
			t.mu.Unlock()
			return "cleared"
		}
		if prev.timer != nil {
			prev.timer.Stop()
		}
		delete(t.entries, chatID)
		outSender := prev.sender
		if outSender == "" {
			outSender = sender
		}
		t.mu.Unlock()
		t.emit(chatID, outSender, code, "", false)
		return "cleared"
	}

	now := t.now()
	remaining := t.expiry
	if !eventTS.IsZero() {
		age := now.Sub(eventTS)
		if age >= t.expiry {
			t.mu.Unlock()
			return "stale"
		}
		if age > 0 {
			remaining = t.expiry - age
		}
	}

	if prev, ok := t.entries[chatID]; ok && prev.timer != nil {
		prev.timer.Stop()
	}
	gen := t.nextGen
	t.nextGen++
	entry := &museStatusEntry{
		chatID:    chatID,
		sender:    sender,
		code:      code,
		text:      label,
		updatedAt: eventTS,
		gen:       gen,
	}
	entry.timer = time.AfterFunc(remaining, func() { t.onExpire(chatID, gen) })
	t.entries[chatID] = entry
	t.mu.Unlock()

	t.emit(chatID, sender, code, label, true)
	return "active"
}

func (t *MuseStatusTracker) onExpire(chatID string, gen uint64) {
	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	entry, ok := t.entries[chatID]
	if !ok || entry.gen != gen || t.closed {
		t.mu.Unlock()
		return
	}
	delete(t.entries, chatID)
	sender := entry.sender
	t.mu.Unlock()

	t.emit(chatID, sender, "", "", false)
}

// Current returns the active status label for chatID, if any.
func (t *MuseStatusTracker) Current(chatID string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.entries[chatID]
	if !ok {
		return "", false
	}
	return entry.text, true
}

func (t *MuseStatusTracker) StopAll() {
	t.stopAll(false)
}

func (t *MuseStatusTracker) Shutdown() {
	t.stopAll(true)
}

func (t *MuseStatusTracker) stopAll(closeTracker bool) {
	t.emitMu.Lock()
	defer t.emitMu.Unlock()

	t.mu.Lock()
	if closeTracker {
		t.closed = true
	}
	var toClear []museStatusEntry
	for _, entry := range t.entries {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		toClear = append(toClear, *entry)
	}
	t.entries = make(map[string]*museStatusEntry)
	t.mu.Unlock()

	for _, entry := range toClear {
		t.emit(entry.chatID, entry.sender, "", "", false)
	}
}

var museBootstrapBackoffs = []time.Duration{
	1 * time.Minute,
	2 * time.Minute,
	5 * time.Minute,
	15 * time.Minute,
}

// Events exempted from last-write-wins (ts_ms, seq) deduplication by WhatsApp Web.
var museExemptEvents = map[string]bool{
	"agent.status":         true,
	"hitl.approval_record": true,
	"identity.updated":     true,
	"notification":         true,
}

type hatchEnvelope struct {
	Version int             `json:"version"`
	Type    string          `json:"type"`
	Status  string          `json:"status,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

type hatchResPayload struct {
	Method       string          `json:"method"`
	Body         json.RawMessage `json:"body"`
	BodyEncoding string          `json:"body_encoding,omitempty"`
	ErrorCode    string          `json:"error_code,omitempty"`
	ErrorMessage string          `json:"error_message,omitempty"`
}

type hatchResBody struct {
	Accepted     []string `json:"accepted"`
	ErrorCode    string   `json:"error_code,omitempty"`
	ErrorMessage string   `json:"error_message,omitempty"`
}

type hatchEventPayload struct {
	Event   string          `json:"event"`
	Seq     int64           `json:"seq"`
	TsMs    int64           `json:"ts_ms"`
	Payload json.RawMessage `json:"payload"`
}

type hatchStatusPayload struct {
	ActivityCode  string `json:"activity_code"`
	ActivityText  string `json:"activity_text"`
	ActivityEmoji string `json:"activity_emoji"`
	AgentID       string `json:"agent_id"`
	IsThread      bool   `json:"is_thread"`
	SessionID     string `json:"session_id"`
	MessageID     string `json:"message_id"`
}

type hatchIdentityPayload struct {
	Name   *string              `json:"name"`
	Avatar *hatchIdentityAvatar `json:"avatar"`
}

type hatchIdentityAvatar struct {
	SecureImage         *hatchMedia       `json:"secure_image"`
	SecureVideoVariants []json.RawMessage `json:"secure_video_variants"`
}

type hatchMedia struct {
	MediaType        string `json:"media_type"`
	DirectPath       string `json:"direct_path"`
	MediaKeyB64      string `json:"media_key_b64"`
	FileEncSHA256B64 string `json:"file_enc_sha256_b64"`
	FileSHA256B64    string `json:"file_sha256_b64"`
	MimeType         string `json:"mime_type"`
	FileLength       uint64 `json:"file_length"`
	SidecarB64       string `json:"sidecar_b64"`
	URL              string `json:"url"`
}

type hatchABProfile struct {
	Name         string `json:"name"`
	ProfileThumb string `json:"profile_thumb"`
}

// MuseBootstrapOptions configures rate-limited channel.bootstrap requests and
// A/B prop 26190 fetches for Muse.
type MuseBootstrapOptions struct {
	Now            func() time.Time
	Cooldown       time.Duration
	PendingTimeout time.Duration
	Backoffs       []time.Duration
	ABPropCooldown time.Duration
	HasMuseChat    func() bool
	SendBootstrap  func(ctx context.Context, data []byte, requestID string, tsMs int64) error
	FetchABProps   func(ctx context.Context) (*waBinary.Node, error)
	OnABProfile    func(ctx context.Context, profile hatchABProfile)
}

type pendingHatchReq struct {
	requestID  string
	method     string
	sentAt     time.Time
	approvalID string
	decision   string
	onResponse func(env hatchEnvelope, res hatchResPayload, body hatchResBody) string
}

// MuseMetadataController enforces rate limits and backoff for Muse's
// channel.bootstrap requests and A/B prop 26190 queries, and tracks multiple
// concurrent pending hatch requestIDs (bootstrap + hitl.approval.decide).
type MuseMetadataController struct {
	mu             sync.Mutex
	now            func() time.Time
	cooldown       time.Duration
	pendingTimeout time.Duration
	backoffs       []time.Duration
	abCooldown     time.Duration
	hasMuseChat    func() bool
	sendBootstrap  func(ctx context.Context, data []byte, requestID string, tsMs int64) error
	fetchABProps   func(ctx context.Context) (*waBinary.Node, error)
	onABProfile    func(ctx context.Context, profile hatchABProfile)

	bootstrapReqID string
	pendingSince   time.Time
	pendingReqs    map[string]pendingHatchReq
	lastAckAt      time.Time
	nextRetryAt    time.Time
	failures       int
	lastABFetch    time.Time
	abNextRetryAt  time.Time
	abFailures     int
	abInFlight     bool
	sendInFlight   bool
}

func NewMuseMetadataController(opts MuseBootstrapOptions) *MuseMetadataController {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	cooldown := opts.Cooldown
	if cooldown <= 0 {
		cooldown = museBootstrapCooldown
	}
	pending := opts.PendingTimeout
	if pending <= 0 {
		pending = museBootstrapPendingExpiry
	}
	backoffs := opts.Backoffs
	if len(backoffs) == 0 {
		backoffs = museBootstrapBackoffs
	}
	abCooldown := opts.ABPropCooldown
	if abCooldown <= 0 {
		abCooldown = museABPropCooldown
	}
	return &MuseMetadataController{
		now:            nowFn,
		cooldown:       cooldown,
		pendingTimeout: pending,
		backoffs:       append([]time.Duration(nil), backoffs...),
		abCooldown:     abCooldown,
		hasMuseChat:    opts.HasMuseChat,
		sendBootstrap:  opts.SendBootstrap,
		fetchABProps:   opts.FetchABProps,
		onABProfile:    opts.OnABProfile,
		pendingReqs:    make(map[string]pendingHatchReq),
	}
}

// RegisterPending tracks an outgoing hatch requestID (such as hitl.approval.decide)
// so concurrent bootstrap and decision responses match accurately in any order.
func (c *MuseMetadataController) RegisterPending(req pendingHatchReq) {
	if c == nil || req.requestID == "" {
		return
	}
	c.mu.Lock()
	if c.pendingReqs == nil {
		c.pendingReqs = make(map[string]pendingHatchReq)
	}
	c.pendingReqs[req.requestID] = req
	c.mu.Unlock()
}

// CancelPending stops tracking requestID (e.g., on timeout, send failure, or settlement).
func (c *MuseMetadataController) CancelPending(requestID string) {
	if c == nil || requestID == "" {
		return
	}
	c.mu.Lock()
	delete(c.pendingReqs, requestID)
	c.mu.Unlock()
}

// ClearPending drops only the in-flight bootstrap request on disconnect,
// keeping the ack cooldown, bootstrap backoff, and A/B prop fetch state so a
// flaky connection cannot trigger a hidden message on every reconnect.
func (c *MuseMetadataController) ClearPending() {
	c.mu.Lock()
	if c.bootstrapReqID != "" {
		delete(c.pendingReqs, c.bootstrapReqID)
	}
	c.bootstrapReqID = ""
	c.pendingSince = time.Time{}
	c.sendInFlight = false
	c.mu.Unlock()
}

// Reset clears all bootstrap, pending request, and A/B prop state on logout or account switch.
func (c *MuseMetadataController) Reset() {
	c.mu.Lock()
	c.bootstrapReqID = ""
	c.pendingSince = time.Time{}
	c.pendingReqs = make(map[string]pendingHatchReq)
	c.lastAckAt = time.Time{}
	c.nextRetryAt = time.Time{}
	c.failures = 0
	c.lastABFetch = time.Time{}
	c.abNextRetryAt = time.Time{}
	c.abFailures = 0
	c.abInFlight = false
	c.sendInFlight = false
	c.mu.Unlock()
}

// MaybeBootstrap sends channel.bootstrap for ["agent.status","identity.updated","hitl.snapshot"]
// when the account has a Muse chat and cooldown/pending/backoff allow it.
// Returns true if a request was sent.
func (c *MuseMetadataController) MaybeBootstrap(ctx context.Context) bool {
	return c.maybeBootstrap(ctx, false)
}

// ForceBootstrapForSnapshot requests one fresh snapshot bypassing the 5-minute
// ack cooldown (used at most once per approval decision on timeout or conflict).
func (c *MuseMetadataController) ForceBootstrapForSnapshot(ctx context.Context) bool {
	return c.maybeBootstrap(ctx, true)
}

func (c *MuseMetadataController) maybeBootstrap(ctx context.Context, bypassCooldown bool) bool {
	if c == nil || c.sendBootstrap == nil {
		return false
	}
	if c.hasMuseChat != nil && !c.hasMuseChat() {
		return false
	}

	now := c.now()
	c.mu.Lock()
	if c.sendInFlight {
		c.mu.Unlock()
		return false
	}
	if c.bootstrapReqID != "" {
		if now.Sub(c.pendingSince) < c.pendingTimeout {
			c.mu.Unlock()
			return false
		}
		// Previous request timed out; treat as failure and advance backoff.
		delete(c.pendingReqs, c.bootstrapReqID)
		c.bootstrapReqID = ""
		c.recordFailureLocked(now)
	}
	if !bypassCooldown && !c.lastAckAt.IsZero() && now.Sub(c.lastAckAt) < c.cooldown {
		c.mu.Unlock()
		return false
	}
	if !bypassCooldown && !c.nextRetryAt.IsZero() && now.Before(c.nextRetryAt) {
		c.mu.Unlock()
		return false
	}
	reqID := newUUIDv4()
	c.bootstrapReqID = reqID
	c.pendingSince = now
	if c.pendingReqs == nil {
		c.pendingReqs = make(map[string]pendingHatchReq)
	}
	c.pendingReqs[reqID] = pendingHatchReq{
		requestID: reqID,
		method:    "channel.bootstrap",
		sentAt:    now,
	}
	c.sendInFlight = true
	c.mu.Unlock()

	payload := buildBootstrapRequest()
	err := c.sendBootstrap(ctx, payload, reqID, now.UnixMilli())

	c.mu.Lock()
	c.sendInFlight = false
	if err != nil {
		if c.bootstrapReqID == reqID {
			c.bootstrapReqID = ""
		}
		delete(c.pendingReqs, reqID)
		c.recordFailureLocked(c.now())
		c.mu.Unlock()
		fmt.Printf("[MUSE_META] event=channel.bootstrap code=req outcome=send_error\n")
		return false
	}
	c.mu.Unlock()
	fmt.Printf("[MUSE_META] event=channel.bootstrap code=req outcome=sent\n")
	return true
}

// NewHatchResEnvelopeForTest constructs a hatchEnvelope for external tests.
func NewHatchResEnvelopeForTest(status string, payloadJSON string) hatchEnvelope {
	return hatchEnvelope{
		Version: hatchVersion,
		Type:    "res",
		Status:  status,
		Payload: json.RawMessage(payloadJSON),
	}
}

// HandleResponse matches a hatch type:"res" message against all pending
// requestIDs (channel.bootstrap and hitl.approval.decide). Returns
// (eventName, outcome, sanitizedErrorCode); never exposes error_message.
func (c *MuseMetadataController) HandleResponse(requestID string, env hatchEnvelope) (string, string) {
	_, outcome, errCode := c.HandleResponseDetailed(requestID, env)
	return outcome, errCode
}

func (c *MuseMetadataController) HandleResponseDetailed(requestID string, env hatchEnvelope) (string, string, string) {
	if c == nil {
		return "unknown", "ignored", ""
	}
	c.mu.Lock()
	pending, matched := c.pendingReqs[requestID]
	if requestID == "" || !matched {
		c.mu.Unlock()
		return "unknown", "unmatched", ""
	}
	now := c.now()
	delete(c.pendingReqs, requestID)
	if c.bootstrapReqID == requestID {
		c.bootstrapReqID = ""
		c.pendingSince = time.Time{}
	}
	var res hatchResPayload
	resErr := json.Unmarshal(env.Payload, &res)
	var body hatchResBody
	if resErr == nil && len(res.Body) > 0 {
		_ = json.Unmarshal(res.Body, &body)
	}

	if pending.method != "channel.bootstrap" {
		c.mu.Unlock()
		if resErr != nil {
			res = hatchResPayload{}
		}
		if pending.onResponse != nil {
			outcome := pending.onResponse(env, res, body)
			return pending.method, outcome, ""
		}
		return pending.method, "handled", ""
	}

	if resErr != nil {
		c.recordFailureLocked(now)
		c.mu.Unlock()
		return "channel.bootstrap", "invalid_payload", ""
	}
	if res.BodyEncoding != "" {
		c.recordFailureLocked(now)
		c.mu.Unlock()
		return "channel.bootstrap", "unsupported_encoding", ""
	}
	if env.Status != "ok" {
		errCode := strings.TrimSpace(res.ErrorCode)
		if errCode == "" {
			errCode = strings.TrimSpace(body.ErrorCode)
		}
		c.recordFailureLocked(now)
		c.mu.Unlock()
		if errCode != "" {
			return "channel.bootstrap", "error", sanitizeLogToken(errCode)
		}
		return "channel.bootstrap", "error", ""
	}
	if res.Method != "channel.bootstrap" {
		c.recordFailureLocked(now)
		c.mu.Unlock()
		return "channel.bootstrap", "wrong_method", ""
	}
	hasStatus := false
	hasIdentity := false
	hasSnapshot := false
	for _, s := range body.Accepted {
		switch s {
		case "agent.status":
			hasStatus = true
		case "identity.updated":
			hasIdentity = true
		case "hitl.snapshot":
			hasSnapshot = true
		}
	}
	if !hasStatus || !hasIdentity {
		c.recordFailureLocked(now)
		c.mu.Unlock()
		return "channel.bootstrap", "missing_sections", ""
	}
	c.lastAckAt = now
	c.nextRetryAt = time.Time{}
	c.failures = 0
	c.mu.Unlock()
	if !hasSnapshot {
		fmt.Printf("[MUSE_META] event=channel.bootstrap code=hitl.snapshot outcome=missing_section\n")
	}
	return "channel.bootstrap", "ack", ""
}

func (c *MuseMetadataController) recordFailureLocked(now time.Time) {
	idx := c.failures
	if idx >= len(c.backoffs) {
		idx = len(c.backoffs) - 1
	}
	c.nextRetryAt = now.Add(c.backoffs[idx])
	c.failures++
}

func (c *MuseMetadataController) recordABFailureLocked(now time.Time) {
	idx := c.abFailures
	if idx >= len(c.backoffs) {
		idx = len(c.backoffs) - 1
	}
	c.abNextRetryAt = now.Add(c.backoffs[idx])
	c.abFailures++
}

// MaybeFetchABProfile queries A/B prop 26190 at most once per abCooldown after
// success (and retries with bootstrap backoff on failure) when the account has
// a Muse chat. Logs only node names, attribute names, and whether 26190 is
// present (never other prop values).
func (c *MuseMetadataController) MaybeFetchABProfile(ctx context.Context) bool {
	if c == nil || c.fetchABProps == nil {
		return false
	}
	if c.hasMuseChat != nil && !c.hasMuseChat() {
		return false
	}
	now := c.now()
	c.mu.Lock()
	if c.abInFlight {
		c.mu.Unlock()
		return false
	}
	if !c.lastABFetch.IsZero() && now.Sub(c.lastABFetch) < c.abCooldown {
		c.mu.Unlock()
		return false
	}
	if !c.abNextRetryAt.IsZero() && now.Before(c.abNextRetryAt) {
		c.mu.Unlock()
		return false
	}
	c.abInFlight = true
	c.mu.Unlock()

	node, err := c.fetchABProps(ctx)

	c.mu.Lock()
	c.abInFlight = false
	if err != nil {
		c.recordABFailureLocked(c.now())
		c.mu.Unlock()
		fmt.Printf("[MUSE_META] event=abprops code=fetch outcome=error\n")
		return false
	}
	c.lastABFetch = c.now()
	c.abFailures = 0
	c.abNextRetryAt = time.Time{}
	c.mu.Unlock()

	nodes, attrs, found, profile := inspectABPropsNode(node)
	fmt.Printf("[MUSE_META] event=abprops code=%s outcome=ok found=%v nodes=%v attrs=%v\n",
		museABPropCode, found, nodes, attrs)
	if found && c.onABProfile != nil {
		c.onABProfile(ctx, profile)
	}
	return true
}

func buildBootstrapRequest() []byte {
	// Intentionally omit "accepts_encoding".
	body := map[string]interface{}{
		"version": hatchVersion,
		"type":    "req",
		"payload": map[string]interface{}{
			"method": "channel.bootstrap",
			"params": map[string]interface{}{
				"sections": []string{"agent.status", "identity.updated", "hitl.snapshot"},
			},
		},
	}
	b, _ := json.Marshal(body)
	return b
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// inspectABPropsNode walks an abt IQ response tree collecting only node tag
// names and attribute key names (never unrelated values), and extracts prop
// 26190 if present.
func inspectABPropsNode(root *waBinary.Node) (nodeNames []string, attrNames []string, found bool, profile hatchABProfile) {
	if root == nil {
		return nil, nil, false, hatchABProfile{}
	}
	nodeSet := map[string]bool{}
	attrSet := map[string]bool{}
	var walk func(n *waBinary.Node)
	walk = func(n *waBinary.Node) {
		if n == nil {
			return
		}
		if n.Tag != "" {
			nodeSet[n.Tag] = true
		}
		codeVal := ""
		valueStr := ""
		for k, v := range n.Attrs {
			attrSet[k] = true
			if k == "config_code" || k == "code" {
				codeVal = fmt.Sprint(v)
			} else if k == "config_value" || k == "value" {
				if s, ok := v.(string); ok {
					valueStr = s
				} else if b, ok := v.([]byte); ok {
					valueStr = string(b)
				}
			}
		}
		if codeVal == museABPropCode {
			found = true
			raw := valueStr
			if raw == "" {
				if b, ok := n.Content.([]byte); ok {
					raw = string(b)
				} else if s, ok := n.Content.(string); ok {
					raw = s
				}
			}
			if raw != "" {
				var parsed hatchABProfile
				if json.Unmarshal([]byte(raw), &parsed) == nil {
					profile = parsed
				}
			}
		}
		if children, ok := n.Content.([]waBinary.Node); ok {
			for i := range children {
				walk(&children[i])
			}
		}
	}
	walk(root)
	for k := range nodeSet {
		nodeNames = append(nodeNames, k)
	}
	for k := range attrSet {
		attrNames = append(attrNames, k)
	}
	sort.Strings(nodeNames)
	sort.Strings(attrNames)
	return nodeNames, attrNames, found, profile
}

// isAllowedWhatsAppURL permits only https://*.whatsapp.net/ URLs with no
// userinfo and default/empty port.
func isAllowedWhatsAppURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.HasSuffix(host, ".whatsapp.net") || len(host) <= len(".whatsapp.net") {
		return false
	}
	port := u.Port()
	return port == "" || port == "443"
}

// isSafeAvatarImage validates that an avatar payload is non-empty, within
// maxMuseAvatarBytes, has an image/* MIME (when supplied), sniffs as a raster
// image, and is not SVG/HTML/XML.
func isSafeAvatarImage(contentType string, data []byte) (ext string, ok bool) {
	if len(data) == 0 || len(data) > maxMuseAvatarBytes {
		return "", false
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if ct != "" {
		if strings.Contains(ct, "svg") || !strings.HasPrefix(ct, "image/") {
			return "", false
		}
	}
	sniff := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
	if !strings.HasPrefix(sniff, "image/") || strings.Contains(sniff, "svg") {
		return "", false
	}
	switch sniff {
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	case "image/jpeg":
		return ".jpg", true
	default:
		return "", false
	}
}

func decodeHatchBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

func isEmptyHatchIdentity(p *hatchIdentityPayload) bool {
	if p == nil {
		return true
	}
	hasName := p.Name != nil && strings.TrimSpace(*p.Name) != ""
	hasImage := p.Avatar != nil && p.Avatar.SecureImage != nil
	hasVideo := p.Avatar != nil && len(p.Avatar.SecureVideoVariants) > 0
	return !hasName && !hasImage && !hasVideo
}

func sanitizeLogToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 48 {
			break
		}
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

func (h *WhatsAppEventHandler) museController() *MuseMetadataController {
	h.museMetaMu.Lock()
	defer h.museMetaMu.Unlock()
	if h.museMeta == nil {
		h.museMeta = NewMuseMetadataController(MuseBootstrapOptions{
			HasMuseChat: func() bool {
				return h.msgStore != nil && h.msgStore.HasChat(waTypes.MuseJID.String())
			},
			SendBootstrap: func(ctx context.Context, data []byte, requestID string, tsMs int64) error {
				if h.waClient == nil {
					return errors.New("whatsapp client unavailable")
				}
				_, err := h.waClient.SendAIMetadataOperation(ctx, waTypes.MuseJID, data, requestID, tsMs)
				return err
			},
			FetchABProps: func(ctx context.Context) (*waBinary.Node, error) {
				if h.waClient == nil {
					return nil, errors.New("whatsapp client unavailable")
				}
				return h.waClient.FetchABPropsNode(ctx)
			},
			OnABProfile: h.applyMuseABProfile,
		})
	}
	return h.museMeta
}

// SetMuseMetadataController installs a custom controller (used by tests).
func (h *WhatsAppEventHandler) SetMuseMetadataController(c *MuseMetadataController) {
	h.museMetaMu.Lock()
	h.museMeta = c
	h.museMetaMu.Unlock()
}

// SetMuseEncryptedDownloader overrides WhatsApp encrypted media download (used by tests).
func (h *WhatsAppEventHandler) SetMuseEncryptedDownloader(fn func(ctx context.Context, directPath string, encHash, fileHash, mediaKey []byte) ([]byte, error)) {
	h.museMetaMu.Lock()
	h.museEncryptedDownloader = fn
	h.museMetaMu.Unlock()
}

func (h *WhatsAppEventHandler) museStatusTracker() *MuseStatusTracker {
	h.museMetaMu.Lock()
	defer h.museMetaMu.Unlock()
	if h.museStatus == nil {
		h.museStatus = NewMuseStatusTracker(MuseStatusOptions{
			Emit: h.broadcastBotStatus,
		})
	}
	return h.museStatus
}

// SetMuseStatusTracker installs a custom status tracker (used by tests).
func (h *WhatsAppEventHandler) SetMuseStatusTracker(t *MuseStatusTracker) {
	h.museMetaMu.Lock()
	h.museStatus = t
	h.museMetaMu.Unlock()
}

func (h *WhatsAppEventHandler) broadcastBotStatus(chatID, sender, code, text string, active bool) {
	if h.httpServer == nil {
		return
	}
	payload := map[string]interface{}{
		"chatId":     chatID,
		"sender":     sender,
		"statusText": text,
		"active":     active,
	}
	if code != "" {
		payload["code"] = code
	}
	h.httpServer.BroadcastMessage("bot_status", payload)
}

type museMediaJob struct {
	epoch    uint64
	ctx      context.Context
	isABProp bool
	media    *hatchMedia
	abThumb  string
}

func (h *WhatsAppEventHandler) ensureMuseEpochLocked() (uint64, context.Context) {
	if h.museEpochCtx == nil {
		h.museEpochCtx, h.museEpochCancel = context.WithCancel(context.Background())
	}
	return h.museEpoch, h.museEpochCtx
}

func (h *WhatsAppEventHandler) currentMuseEpoch() uint64 {
	h.museMetaMu.Lock()
	defer h.museMetaMu.Unlock()
	return h.museEpoch
}

func (h *WhatsAppEventHandler) enqueueMuseMediaJob(job museMediaJob) {
	h.museMetaMu.Lock()
	if job.epoch != h.museEpoch {
		h.museMetaMu.Unlock()
		return
	}
	// Keep only the newest queued photo download of the same kind so a burst of
	// identity updates processes arrival-ordered without wasting downloads.
	kept := h.museJobQueue[:0]
	for _, existing := range h.museJobQueue {
		if existing.epoch == job.epoch && existing.isABProp == job.isABProp {
			continue
		}
		kept = append(kept, existing)
	}
	h.museJobQueue = append(kept, job)
	if !h.museWorkerRunning {
		h.museWorkerRunning = true
		h.museWorkerDone = make(chan struct{})
		go h.runMuseMediaWorker()
	}
	h.museMetaMu.Unlock()
}

func (h *WhatsAppEventHandler) runMuseMediaWorker() {
	for {
		h.museMetaMu.Lock()
		if len(h.museJobQueue) == 0 {
			h.museWorkerRunning = false
			done := h.museWorkerDone
			h.museWorkerDone = nil
			h.museMetaMu.Unlock()
			if done != nil {
				close(done)
			}
			return
		}
		job := h.museJobQueue[0]
		h.museJobQueue = h.museJobQueue[1:]
		currentEpoch := h.museEpoch
		h.museMetaMu.Unlock()

		if job.epoch != currentEpoch || job.ctx.Err() != nil {
			continue
		}
		if job.isABProp {
			h.downloadAndPersistMuseABAvatar(job.ctx, job.epoch, job.abThumb)
		} else {
			outcome := h.downloadAndPersistMuseCustomAvatar(job.ctx, job.epoch, job.media)
			fmt.Printf("[MUSE_META] event=identity.updated code=- outcome=%s\n", outcome)
		}
	}
}

// WaitMuseIdentityIdle waits until any queued background Muse identity or A/B
// avatar downloads have finished (used by tests).
func (h *WhatsAppEventHandler) WaitMuseIdentityIdle() {
	for {
		h.museMetaMu.Lock()
		done := h.museWorkerDone
		h.museMetaMu.Unlock()
		if done == nil {
			return
		}
		<-done
	}
}

// ClearMuseTransient drops the pending bootstrap request and active Muse status
// on disconnect while preserving ack cooldown, backoff, and A/B fetch state.
func (h *WhatsAppEventHandler) ClearMuseTransient() {
	h.museMetaMu.Lock()
	c := h.museMeta
	s := h.museStatus
	h.museMetaMu.Unlock()
	if c != nil {
		c.ClearPending()
	}
	if s != nil {
		s.StopAll()
	}
}

// MuseApprovalManager returns the per-account in-memory approval manager.
func (h *WhatsAppEventHandler) MuseApprovalManager() *MuseApprovalManager {
	h.museMetaMu.Lock()
	defer h.museMetaMu.Unlock()
	if h.museApprovals == nil {
		h.museApprovals = NewMuseApprovalManager(MuseApprovalOptions{
			Emit: h.broadcastBotApproval,
			SendDecide: func(ctx context.Context, data []byte, requestID string, tsMs int64) error {
				if h.waClient == nil {
					return whatsapp.ErrNotLoggedIn
				}
				_, err := h.waClient.SendAIMetadataOperation(ctx, waTypes.MuseJID, data, requestID, tsMs)
				return err
			},
			RegisterPending: func(req pendingHatchReq) {
				h.museController().RegisterPending(req)
			},
			CancelPending: func(requestID string) {
				h.museController().CancelPending(requestID)
			},
			RefreshSnapshot: func(ctx context.Context) {
				h.museController().ForceBootstrapForSnapshot(ctx)
			},
		})
	}
	return h.museApprovals
}

// SetMuseApprovalManager installs a custom approval manager (used by tests).
func (h *WhatsAppEventHandler) SetMuseApprovalManager(m *MuseApprovalManager) {
	h.museMetaMu.Lock()
	h.museApprovals = m
	h.museMetaMu.Unlock()
}

func (h *WhatsAppEventHandler) broadcastBotApproval(approval chatmodel.BotApproval, removed bool) {
	if h.httpServer == nil {
		return
	}
	h.httpServer.BroadcastMessage("bot_approval", map[string]interface{}{
		"approval": approval,
		"removed":  removed,
	})
}

// ResetMuseAccount cancels in-flight Muse downloads, advances the account epoch
// so late results cannot write to the next account, clears all bootstrap and
// A/B state, clears in-memory approvals, and clears active status. Used on
// logout and account switch.
func (h *WhatsAppEventHandler) ResetMuseAccount() {
	h.museMetaMu.Lock()
	h.museEpoch++
	cancel := h.museEpochCancel
	h.museEpochCtx = nil
	h.museEpochCancel = nil
	h.museJobQueue = nil
	c := h.museMeta
	s := h.museStatus
	a := h.museApprovals
	h.museMetaMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if c != nil {
		c.Reset()
	}
	if s != nil {
		s.StopAll()
	}
	if a != nil {
		a.Reset()
	}
}

// ShutdownMuseStatus cancels in-flight Muse media work and permanently stops
// Muse status and approval timers on exit.
func (h *WhatsAppEventHandler) ShutdownMuseStatus() {
	h.museMetaMu.Lock()
	h.museEpoch++
	cancel := h.museEpochCancel
	h.museEpochCtx = nil
	h.museEpochCancel = nil
	h.museJobQueue = nil
	s := h.museStatus
	a := h.museApprovals
	h.museMetaMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s != nil {
		s.Shutdown()
	}
	if a != nil {
		a.Shutdown()
	}
}

// OnChatOpened triggers a rate-limited Muse bootstrap when the user opens the
// Muse chat. Safe to call for any chat ID.
func (h *WhatsAppEventHandler) OnChatOpened(chatID string) {
	if chatmodel.BotKind(chatID) != chatmodel.BotMuse {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		h.museController().MaybeBootstrap(ctx)
	}()
}

// handleAIMetadataEvent decodes protocolMessage.aiMetadataOperation.hatchMetadataSync
// strictly from types.MuseJID (non-group, not fromMe) without ever touching
// message storage, contacts, or unread counts, and never logs activity text,
// names, URLs, error messages, or sender JIDs.
func (h *WhatsAppEventHandler) handleAIMetadataEvent(evt *events.Message) {
	if evt == nil || evt.Message == nil {
		return
	}
	if evt.Info.IsGroup || evt.Info.IsFromMe ||
		evt.Info.Chat.ToNonAD() != waTypes.MuseJID ||
		evt.Info.Sender.ToNonAD() != waTypes.MuseJID {
		fmt.Printf("[MUSE_META] event=unknown code=- outcome=rejected_sender\n")
		return
	}
	syncMsg := evt.Message.GetProtocolMessage().GetAiMetadataOperation().GetHatchMetadataSync()
	if syncMsg == nil || len(syncMsg.GetData()) == 0 {
		fmt.Printf("[MUSE_META] event=unknown code=- outcome=empty\n")
		return
	}

	var env hatchEnvelope
	if err := json.Unmarshal(syncMsg.GetData(), &env); err != nil {
		fmt.Printf("[MUSE_META] event=unknown code=- outcome=invalid_json\n")
		return
	}
	if env.Version != hatchVersion {
		fmt.Printf("[MUSE_META] event=unknown code=- outcome=bad_version\n")
		return
	}

	switch env.Type {
	case "res":
		eventName, outcome, errCode := h.museController().HandleResponseDetailed(syncMsg.GetRequestID(), env)
		codeLabel := "res"
		if errCode != "" {
			codeLabel = errCode
		}
		fmt.Printf("[MUSE_META] event=%s code=%s outcome=%s\n", eventName, codeLabel, outcome)
	case "event":
		var evPayload hatchEventPayload
		if err := json.Unmarshal(env.Payload, &evPayload); err != nil || strings.TrimSpace(evPayload.Event) == "" {
			fmt.Printf("[MUSE_META] event=unknown code=- outcome=invalid_event\n")
			return
		}
		eventName := strings.TrimSpace(evPayload.Event)
		botJID := waTypes.MuseJID
		if !museExemptEvents[eventName] && h.msgStore != nil {
			apply, err := h.msgStore.ShouldApplyMetadataEvent(botJID.String(), eventName, evPayload.TsMs, evPayload.Seq)
			if err != nil {
				fmt.Printf("[MUSE_META] event=%s code=- outcome=dedupe_error\n", sanitizeLogToken(eventName))
				return
			}
			if !apply {
				fmt.Printf("[MUSE_META] event=%s code=- outcome=stale\n", sanitizeLogToken(eventName))
				return
			}
		}

		switch eventName {
		case "identity.updated":
			outcome := h.handleMuseIdentityUpdated(botJID.String(), evPayload.Payload)
			fmt.Printf("[MUSE_META] event=identity.updated code=- outcome=%s\n", outcome)
		case "agent.status":
			var st hatchStatusPayload
			if err := json.Unmarshal(evPayload.Payload, &st); err != nil {
				fmt.Printf("[MUSE_META] event=agent.status code=- outcome=invalid_payload\n")
				return
			}
			var eventTS time.Time
			if evPayload.TsMs > 0 {
				eventTS = time.UnixMilli(evPayload.TsMs)
			} else if !evt.Info.Timestamp.IsZero() {
				eventTS = evt.Info.Timestamp
			}
			outcome := h.museStatusTracker().Apply(botJID.String(), botJID.String(), st, eventTS)
			if strings.EqualFold(strings.TrimSpace(st.ActivityCode), "needs_approval") {
				h.stopBotTypingFor(botJID.String(), botJID.String())
			}
			// Never log activity_text, activity_emoji, names, or URLs.
			fmt.Printf("[MUSE_META] event=agent.status code=%s outcome=%s\n", sanitizeLogToken(st.ActivityCode), outcome)
		case "hitl.approval_record":
			pType, dKind, outcome := h.MuseApprovalManager().ApplyRecord(evPayload.Payload, botJID.String())
			// Never log question text, details, previews, approval IDs, URLs, or error_message.
			fmt.Printf("[MUSE_META] event=hitl.approval_record type=%s kind=%s outcome=%s\n", pType, dKind, outcome)
		default:
			fmt.Printf("[MUSE_META] event=%s code=- outcome=unknown\n", sanitizeLogToken(eventName))
		}
	default:
		fmt.Printf("[MUSE_META] event=unknown code=- outcome=unknown_type\n")
	}
}

func (h *WhatsAppEventHandler) handleMuseIdentityUpdated(botJID string, raw json.RawMessage) string {
	var p hatchIdentityPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "invalid_payload"
	}
	if isEmptyHatchIdentity(&p) {
		return "empty"
	}
	if chatmodel.BotKind(botJID) != chatmodel.BotMuse {
		return "rejected_sender"
	}

	// Persist custom name immediately so a slow/failing photo download never
	// delays renaming or blocks message handling.
	nameOutcome := ""
	if p.Name != nil {
		if h.msgStore == nil {
			return "no_store"
		}
		name := strings.TrimSpace(*p.Name)
		_, changed, err := h.msgStore.UpsertBotIdentity(botJID, chatrepo.BotIdentityPatch{CustomName: &name})
		if err != nil {
			return "store_error"
		}
		if changed {
			h.notifyMuseIdentityChanged("identity")
			nameOutcome = "updated"
		} else {
			nameOutcome = "unchanged"
		}
	}

	if p.Avatar != nil && p.Avatar.SecureImage != nil {
		mediaCopy := *p.Avatar.SecureImage
		h.museMetaMu.Lock()
		epoch, epochCtx := h.ensureMuseEpochLocked()
		h.museMetaMu.Unlock()
		h.enqueueMuseMediaJob(museMediaJob{
			epoch:    epoch,
			ctx:      epochCtx,
			isABProp: false,
			media:    &mediaCopy,
		})
		if nameOutcome == "updated" {
			return "updated_avatar_queued"
		}
		return "avatar_queued"
	}

	if nameOutcome != "" {
		return nameOutcome
	}
	return "ignored"
}

func (h *WhatsAppEventHandler) notifyMuseIdentityChanged(reason string) {
	if h.botIdentity != nil {
		h.botIdentity.InvalidateMuseAvatar()
	}
	if h.httpServer != nil {
		h.httpServer.BroadcastMessage("chats_changed", map[string]string{"reason": "names"})
		h.httpServer.BroadcastMessage("bots_changed", map[string]string{"reason": reason})
	}
}

func (h *WhatsAppEventHandler) downloadAndPersistMuseCustomAvatar(ctx context.Context, epoch uint64, media *hatchMedia) string {
	localURL, err := h.downloadAndSaveMuseImage(ctx, epoch, "muse_custom", media)
	if err != nil {
		if epoch != h.currentMuseEpoch() || ctx.Err() != nil {
			return "stale_account"
		}
		return "avatar_kept"
	}
	if localURL == "" {
		return "avatar_kept"
	}
	if h.msgStore == nil {
		return "no_store"
	}
	h.museMetaMu.Lock()
	if epoch != h.museEpoch || ctx.Err() != nil {
		h.museMetaMu.Unlock()
		return "stale_account"
	}
	_, changed, err := h.msgStore.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{CustomAvatar: &localURL})
	h.museMetaMu.Unlock()
	if err != nil {
		return "store_error"
	}
	if changed {
		h.notifyMuseIdentityChanged("identity")
		return "avatar_updated"
	}
	return "unchanged"
}

func (h *WhatsAppEventHandler) downloadAndSaveMuseImage(ctx context.Context, epoch uint64, prefix string, media *hatchMedia) (string, error) {
	if media == nil {
		return "", nil
	}
	if media.MediaType != "" && !strings.EqualFold(media.MediaType, "image") {
		return "", errors.New("unsupported media type")
	}
	if media.FileLength > maxMuseAvatarBytes {
		return "", errors.New("avatar exceeds size limit")
	}
	if media.URL != "" && !isAllowedWhatsAppURL(media.URL) {
		return "", errors.New("disallowed avatar host")
	}

	mediaKey, err := decodeHatchBase64(media.MediaKeyB64)
	if err != nil {
		return "", err
	}
	encHash, err := decodeHatchBase64(media.FileEncSHA256B64)
	if err != nil {
		return "", err
	}
	fileHash, err := decodeHatchBase64(media.FileSHA256B64)
	if err != nil {
		return "", err
	}

	var data []byte
	directPath := strings.TrimSpace(media.DirectPath)
	if directPath == "" && len(mediaKey) > 0 && media.URL != "" && isAllowedWhatsAppURL(media.URL) {
		if u, parseErr := url.Parse(media.URL); parseErr == nil {
			directPath = u.RequestURI()
		}
	}
	if directPath != "" && len(mediaKey) > 0 {
		dlCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, err = h.downloadEncryptedMuseImage(dlCtx, directPath, encHash, fileHash, mediaKey)
		if err != nil {
			return "", err
		}
	} else if media.URL != "" && len(mediaKey) == 0 {
		dlCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, err = downloadWhatsAppHTTPSImage(dlCtx, media.URL)
		if err != nil {
			return "", err
		}
	} else {
		return "", errors.New("missing encrypted image fields")
	}

	ext, ok := isSafeAvatarImage(media.MimeType, data)
	if !ok {
		return "", errors.New("invalid avatar image")
	}
	if h.storage == nil {
		return "", errors.New("storage unavailable")
	}
	sum := sha256.Sum256(data)
	filename := fmt.Sprintf("%s_%s%s", prefix, hex.EncodeToString(sum[:6]), ext)
	h.museMetaMu.Lock()
	if epoch != h.museEpoch || ctx.Err() != nil {
		h.museMetaMu.Unlock()
		return "", context.Canceled
	}
	saveCtx, saveCancel := context.WithTimeout(ctx, 15*time.Second)
	_, err = h.storage.Save(saveCtx, filename, bytes.NewReader(data))
	saveCancel()
	h.museMetaMu.Unlock()
	if err != nil {
		return "", err
	}
	return "/media/" + filename, nil
}

func (h *WhatsAppEventHandler) downloadEncryptedMuseImage(ctx context.Context, directPath string, encHash, fileHash, mediaKey []byte) ([]byte, error) {
	if h.museEncryptedDownloader != nil {
		return h.museEncryptedDownloader(ctx, directPath, encHash, fileHash, mediaKey)
	}
	if h.waClient == nil {
		return nil, errors.New("whatsapp client unavailable")
	}
	return h.waClient.DownloadEncryptedImage(ctx, directPath, encHash, fileHash, mediaKey)
}

func downloadWhatsAppHTTPSImage(ctx context.Context, rawURL string) ([]byte, error) {
	if !isAllowedWhatsAppURL(rawURL) {
		return nil, errors.New("disallowed avatar host")
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !isAllowedWhatsAppURL(req.URL.String()) {
				return errors.New("blocked redirect host")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if ct != "" && (!strings.HasPrefix(ct, "image/") || strings.Contains(ct, "svg")) {
		return nil, errors.New("unexpected content type")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMuseAvatarBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxMuseAvatarBytes {
		return nil, errors.New("avatar exceeds size limit")
	}
	return data, nil
}

func (h *WhatsAppEventHandler) applyMuseABProfile(ctx context.Context, profile hatchABProfile) {
	if h.msgStore == nil {
		return
	}
	h.museMetaMu.Lock()
	epoch, epochCtx := h.ensureMuseEpochLocked()
	if name := strings.TrimSpace(profile.Name); name != "" {
		if ctx.Err() == nil && epochCtx.Err() == nil {
			if _, changed, err := h.msgStore.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{DefaultName: &name}); err == nil && changed {
				h.museMetaMu.Unlock()
				h.notifyMuseIdentityChanged("default_profile")
				h.museMetaMu.Lock()
			}
		}
	}
	h.museMetaMu.Unlock()

	if thumb := strings.TrimSpace(profile.ProfileThumb); thumb != "" && isAllowedWhatsAppURL(thumb) {
		h.enqueueMuseMediaJob(museMediaJob{
			epoch:    epoch,
			ctx:      epochCtx,
			isABProp: true,
			abThumb:  thumb,
		})
	}
}

func (h *WhatsAppEventHandler) downloadAndPersistMuseABAvatar(ctx context.Context, epoch uint64, thumb string) {
	dlCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, err := downloadWhatsAppHTTPSImage(dlCtx, thumb)
	if err != nil {
		return
	}
	ext, ok := isSafeAvatarImage("", data)
	if !ok || h.storage == nil || h.msgStore == nil {
		return
	}
	sum := sha256.Sum256(data)
	filename := fmt.Sprintf("muse_default_%s%s", hex.EncodeToString(sum[:6]), ext)
	h.museMetaMu.Lock()
	if epoch != h.museEpoch || ctx.Err() != nil {
		h.museMetaMu.Unlock()
		return
	}
	saveCtx, saveCancel := context.WithTimeout(ctx, 15*time.Second)
	_, saveErr := h.storage.Save(saveCtx, filename, bytes.NewReader(data))
	saveCancel()
	if saveErr != nil {
		h.museMetaMu.Unlock()
		return
	}
	localURL := "/media/" + filename
	_, changed, err := h.msgStore.UpsertBotIdentity(waTypes.MuseJID.String(), chatrepo.BotIdentityPatch{DefaultAvatar: &localURL})
	h.museMetaMu.Unlock()
	if err == nil && changed {
		h.notifyMuseIdentityChanged("default_profile")
	}
}
