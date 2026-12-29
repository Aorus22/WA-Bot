package event

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	waTypes "go.mau.fi/whatsmeow/types"

	chatmodel "wa-bot/internal/modules/chat/model"
	"wa-bot/internal/platform/whatsapp"
)

const (
	maxApprovalPreviewBytes   = 16 << 10
	maxApprovalPreviewBlock   = 8
	maxApprovalPreviewItems   = 32
	maxSettledApprovals       = 512
	defaultDecideTimeout      = 40 * time.Second
	defaultSentSettleDelay    = 15 * time.Second
	defaultSettledRemoveDelay = 5 * time.Second
	defaultExpiredRemoveDelay = 60 * time.Second
)

var (
	ErrApprovalNotFound     = errors.New("approval not found")
	ErrApprovalNotPending   = errors.New("approval is not pending")
	ErrApprovalExpired      = errors.New("approval has expired")
	ErrApprovalInFlight     = errors.New("decision already in flight")
	ErrApprovalOptionDenied = errors.New("decision option is not offered")
	ErrApprovalRevConflict  = errors.New("approval revision does not match")
	ErrApprovalSendFailed   = errors.New("could not send decision")
	ErrApprovalSendUnknown  = errors.New("result unknown; could not confirm decision send")
)

func isDefinitelyNotSent(err error) bool {
	return errors.Is(err, whatsapp.ErrNotLoggedIn) ||
		errors.Is(err, whatsapp.ErrNotConnected) ||
		errors.Is(err, whatsmeow.ErrNotLoggedIn) ||
		errors.Is(err, whatsmeow.ErrNotConnected)
}

var safePresentationTypes = map[string]bool{
	"connector":      true,
	"network":        true,
	"device":         true,
	"browser_action": true,
	"outgoing_media": true,
}

var purchasePayloadTypes = map[string]bool{
	"purchase_preapproval":   true,
	"car_rental_reservation": true,
	"purchase_confirmation":  true,
}

func isAllowDecisionKind(kind string) bool {
	return strings.HasPrefix(kind, "allow_") || kind == "auto_allow"
}

func isDenyDecisionKind(kind string) bool {
	return strings.HasPrefix(kind, "deny")
}

func isPurchaseType(payloadType string) bool {
	return purchasePayloadTypes[payloadType] || strings.HasSuffix(payloadType, "_checkout")
}

func defaultOutcomeLabel(decision string) string {
	switch decision {
	case "allow_once":
		return "Allowed once"
	case "allow_session":
		return "Allowed for session"
	case "allow_today":
		return "Allowed today"
	case "allow_always":
		return "Always allowed"
	case "auto_allow":
		return "Allowed"
	case "deny":
		return "Denied"
	case "deny_always":
		return "Always denied"
	default:
		if strings.TrimSpace(decision) == "" {
			return "Answered on another device"
		}
		return "Answered"
	}
}

func hasMeaningfulValue(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == `""` || s == "{}" || s == "[]" || s == "false" {
		return false
	}
	return true
}

func hasPresentField(m map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		if raw, ok := m[k]; ok && hasMeaningfulValue(raw) {
			return true
		}
	}
	return false
}

func isTrueBoolField(m map[string]json.RawMessage, key string) bool {
	raw, ok := m[key]
	if !ok {
		return false
	}
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}

func sanitizePayloadPreview(raw string) string {
	t := strings.TrimSpace(raw)
	switch t {
	case "", "{}", "[]", "null":
		return ""
	default:
		return t
	}
}

func isValidHTTPSPreviewURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return false
	}
	return true
}

// decodeApprovalRecord parses a raw hitl.approval_record event payload into a
// BotApproval and reports whether it should be displayed (visible == true) and
// whether it is pending (vs terminal).
func decodeApprovalRecord(raw json.RawMessage, chatID string, nowMs int64) (approval chatmodel.BotApproval, isPending bool, visible bool, ok bool) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return chatmodel.BotApproval{}, false, false, false
	}
	lifecycle := decodeStringField(top["lifecycle"])

	// Record lives under record, else approval_record, else approval, else top.
	recRaw := raw
	recMap := top
	for _, candidate := range []string{"record", "approval_record", "approval"} {
		if sub, exists := top[candidate]; exists {
			var parsed map[string]json.RawMessage
			if json.Unmarshal(sub, &parsed) == nil && parsed != nil {
				recRaw = sub
				recMap = parsed
				break
			}
		}
	}
	_ = recRaw

	approvalID := strings.TrimSpace(decodeStringField(recMap["approval_id"]))
	if approvalID == "" {
		return chatmodel.BotApproval{}, false, false, false
	}

	decision := strings.TrimSpace(decodeStringField(recMap["decision"]))
	status := strings.TrimSpace(decodeStringField(recMap["status"]))
	lc := strings.ToLower(strings.TrimSpace(lifecycle))
	if lc == "" {
		lc = strings.ToLower(status)
	}
	isPending = decision == "" && (lc == "" || lc == "pending")

	var scopeObj struct {
		ThreadID string `json:"thread_id"`
	}
	if s, exists := recMap["scope"]; exists {
		_ = json.Unmarshal(s, &scopeObj)
	}

	requestedAt := decodeInt64Field(recMap["requested_at_ms"])
	expiresAt := decodeInt64Field(recMap["request_expires_at_ms"])
	if expiresAt < 0 {
		expiresAt = 0
	}
	editable := decodeBoolField(recMap["editable_message_available"])
	revision := int(decodeInt64Field(recMap["message_revision"]))
	if revision < 0 {
		revision = 0
	}
	footer := strings.TrimSpace(decodeStringField(recMap["footer"]))

	var isExclusive bool
	if ex, exists := recMap["is_exclusive"]; exists {
		_ = json.Unmarshal(ex, &isExclusive)
	}

	// Options: skip blank kind or label_text.
	var rawOpts []struct {
		Kind      string `json:"kind"`
		LabelText string `json:"label_text"`
		Label     struct {
			Scope string `json:"scope"`
		} `json:"label"`
	}
	if optsRaw, exists := recMap["decision_options"]; exists {
		_ = json.Unmarshal(optsRaw, &rawOpts)
	}
	var allowOnce, allowOther, otherOpts, denies []chatmodel.ApprovalOption
	for _, opt := range rawOpts {
		k := strings.TrimSpace(opt.Kind)
		label := strings.TrimSpace(opt.LabelText)
		if k == "" || label == "" {
			continue
		}
		item := chatmodel.ApprovalOption{
			Kind:        k,
			LabelText:   label,
			AlwaysScope: strings.TrimSpace(opt.Label.Scope),
		}
		switch {
		case k == "allow_once":
			allowOnce = append(allowOnce, item)
		case isAllowDecisionKind(k):
			allowOther = append(allowOther, item)
		case isDenyDecisionKind(k):
			denies = append(denies, item)
		default:
			otherOpts = append(otherOpts, item)
		}
	}
	options := make([]chatmodel.ApprovalOption, 0, len(allowOnce)+len(allowOther)+len(otherOpts)+len(denies))
	options = append(options, allowOnce...)
	options = append(options, allowOther...)
	options = append(options, otherOpts...)
	options = append(options, denies...)

	// Payload inspection.
	var payloadMap map[string]json.RawMessage
	if pRaw, exists := recMap["payload"]; exists {
		_ = json.Unmarshal(pRaw, &payloadMap)
	}
	payloadType := strings.TrimSpace(decodeStringField(payloadMap["type"]))
	var connectorMap map[string]json.RawMessage
	if sub, exists := payloadMap["connector_payload"]; exists {
		_ = json.Unmarshal(sub, &connectorMap)
	}
	host := ""
	method := ""
	policySubject := ""
	if connectorMap != nil {
		host = strings.TrimSpace(decodeStringField(connectorMap["host"]))
		method = strings.TrimSpace(decodeStringField(connectorMap["method"]))
		policySubject = strings.TrimSpace(decodeStringField(connectorMap["policy_subject"]))
	}
	payloadPreview := ""
	for _, key := range []string{"connector_payload", "network_payload", "device_payload"} {
		if subRaw, exists := payloadMap[key]; exists {
			var sub map[string]json.RawMessage
			if json.Unmarshal(subRaw, &sub) == nil {
				if pv := sanitizePayloadPreview(decodeStringField(sub["payload_preview"])); pv != "" {
					payloadPreview = pv
					break
				}
			}
		}
	}

	// Display inspection (never read icon_url!).
	var displayMap map[string]json.RawMessage
	if dRaw, exists := recMap["display"]; exists {
		_ = json.Unmarshal(dRaw, &displayMap)
	}
	presentationKind := strings.TrimSpace(decodeStringField(displayMap["presentation_kind"]))
	cardTitle := strings.TrimSpace(decodeStringField(displayMap["card_title"]))
	question := ""
	if pqRaw, exists := displayMap["permission_question"]; exists {
		var pq struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(pqRaw, &pq) == nil {
			question = strings.TrimSpace(pq.Text)
		}
	}
	title := cardTitle
	if title == "" {
		title = question
	}
	outcomeLabel := strings.TrimSpace(decodeStringField(displayMap["outcome_label"]))
	if outcomeLabel == "" && !isPending {
		outcomeLabel = defaultOutcomeLabel(decision)
	}

	var detailRows []chatmodel.ApprovalRow
	if rowsRaw, exists := displayMap["detail_rows"]; exists {
		var rawRows []struct {
			Label string `json:"label"`
			Value string `json:"value"`
		}
		if json.Unmarshal(rowsRaw, &rawRows) == nil {
			for _, row := range rawRows {
				l := strings.TrimSpace(row.Label)
				v := strings.TrimSpace(row.Value)
				if l != "" || v != "" {
					detailRows = append(detailRows, chatmodel.ApprovalRow{Label: l, Value: v})
				}
			}
		}
	}

	var previewBlocks []chatmodel.ApprovalPreviewBlock
	previewPresent := false
	previewIncomplete := false
	previewTruncated := false
	if docRaw, exists := displayMap["request_preview_document"]; exists && hasMeaningfulValue(docRaw) {
		previewPresent = true
		var docFooter string
		previewBlocks, docFooter, previewIncomplete, previewTruncated = decodePreviewDocument(docRaw)
		if footer == "" && docFooter != "" {
			footer = docFooter
		}
	}

	// Deny-only evaluation.
	denyOnly := false
	denyReason := ""
	setDeny := func(reason string) {
		if !denyOnly {
			denyOnly = true
			denyReason = reason
		}
	}

	if isPurchaseType(payloadType) {
		setDeny("purchase_or_payment")
	}
	if payloadMap != nil && hasMeaningfulValue(payloadMap["connector_checkout_payload"]) {
		setDeny("purchase_or_payment")
	}
	if hasPresentField(recMap, "payment_revision", "checkout_provider", "payment_selection", "payment_options") {
		setDeny("purchase_or_payment")
	}
	if payloadMap != nil {
		if hasPresentField(payloadMap, "payment_selection", "payment_options") {
			setDeny("purchase_or_payment")
		}
		for k, v := range payloadMap {
			if !strings.HasSuffix(k, "_payload") {
				continue
			}
			var sub map[string]json.RawMessage
			if json.Unmarshal(v, &sub) == nil && hasPresentField(sub, "payment_selection", "payment_options") {
				setDeny("purchase_or_payment")
				break
			}
		}
	}
	if displayMap != nil && hasPresentField(displayMap, "purchase_preapproval", "payment_setup", "payment_provider", "total_promo_caption") {
		setDeny("purchase_or_payment")
	}
	if isTrueBoolField(payloadMap, "credential_selection_required") || isTrueBoolField(payloadMap, "credential_selection_optional") ||
		isTrueBoolField(connectorMap, "credential_selection_required") || isTrueBoolField(connectorMap, "credential_selection_optional") {
		setDeny("credential_selection")
	}
	if payloadType == "browser_task_confirmation" {
		setDeny("browser_task_confirmation")
	} else if !safePresentationTypes[payloadType] {
		setDeny("unsupported_type")
	}
	if strings.EqualFold(presentationKind, "rich") && !safePresentationTypes[payloadType] {
		setDeny("unsupported_rich_type")
	}
	if payloadType == "outgoing_media" {
		// Approval media attachments are not downloaded or rendered yet.
		setDeny("outgoing_media_unrenderable")
	}
	if previewPresent && (previewIncomplete || previewTruncated) && payloadPreview == "" {
		setDeny("incomplete_preview")
	}

	if denyOnly {
		options = denies
	}
	// Pending records without usable options remain visible (no buttons, with a
	// note to answer on the phone) so approvals never hang silently.

	state := "pending"
	if !isPending {
		state = "settled"
	} else if expiresAt > 0 && nowMs >= expiresAt {
		state = "expired"
	}

	attentionMode := strings.ToLower(strings.TrimSpace(decodeStringField(displayMap["attention_mode"])))
	if attentionMode != "background" && attentionMode != "foreground" {
		attentionMode = ""
	}

	approval = chatmodel.BotApproval{
		ID:                       approvalID,
		ChatID:                   chatID,
		ThreadID:                 strings.TrimSpace(scopeObj.ThreadID),
		State:                    state,
		Decision:                 decision,
		OutcomeLabel:             outcomeLabel,
		IsExclusive:              isExclusive,
		RequestedAtMs:            requestedAt,
		ExpiresAtMs:              expiresAt,
		EditableMessageAvailable: editable,
		MessageRevision:          revision,
		PayloadType:              payloadType,
		PresentationKind:         presentationKind,
		Title:                    title,
		Question:                 question,
		PurposeSummary:           strings.TrimSpace(decodeStringField(displayMap["purpose_summary"])),
		SummaryTitle:             strings.TrimSpace(decodeStringField(displayMap["summary_title"])),
		ReviewText:               strings.TrimSpace(decodeStringField(displayMap["review_text"])),
		PermissionCaption:        strings.TrimSpace(decodeStringField(displayMap["permission_caption"])),
		AttentionLabel:           strings.TrimSpace(decodeStringField(displayMap["attention_label"])),
		AttentionMode:            attentionMode,
		RichExplanation:          strings.TrimSpace(decodeStringField(displayMap["rich_explanation"])),
		ScopeSummary:             strings.TrimSpace(decodeStringField(displayMap["scope_summary"])),
		Footer:                   footer,
		IconKey:                  strings.TrimSpace(decodeStringField(displayMap["icon_key"])),
		Host:                     host,
		Method:                   method,
		PolicySubject:            policySubject,
		PayloadPreview:           payloadPreview,
		DetailRows:               detailRows,
		PreviewBlocks:            previewBlocks,
		Options:                  options,
		DenyOnly:                 denyOnly,
		DenyOnlyReason:           denyReason,
	}
	return approval, isPending, true, true
}

func decodePreviewDocument(raw json.RawMessage) (blocks []chatmodel.ApprovalPreviewBlock, footer string, incomplete bool, truncated bool) {
	if len(raw) > maxApprovalPreviewBytes {
		return nil, "", true, false
	}
	var doc struct {
		Version   int               `json:"version"`
		Truncated bool              `json:"truncated"`
		Blocks    []json.RawMessage `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", true, false
	}
	truncated = doc.Truncated
	if doc.Version < 1 || doc.Version > 3 {
		return nil, "", true, truncated
	}
	if len(doc.Blocks) > maxApprovalPreviewBlock {
		incomplete = true
		doc.Blocks = doc.Blocks[:maxApprovalPreviewBlock]
	}
	totalItems := 0
	for idx, blkRaw := range doc.Blocks {
		var hdr struct {
			Type  string `json:"type"`
			Key   string `json:"key"`
			Label string `json:"label"`
			Text  string `json:"text"`
		}
		if err := json.Unmarshal(blkRaw, &hdr); err != nil {
			incomplete = true
			continue
		}
		typ := strings.TrimSpace(hdr.Type)
		label := strings.TrimSpace(hdr.Label)
		switch typ {
		case "text":
			text := strings.TrimSpace(hdr.Text)
			if idx == len(doc.Blocks)-1 && hdr.Key == "approval.footer" && label == "" {
				footer = text
				continue
			}
			blocks = append(blocks, chatmodel.ApprovalPreviewBlock{
				Type:  "text",
				Label: label,
				Text:  text,
			})
		case "fields":
			var body struct {
				Rows []struct {
					Label string `json:"label"`
					Value string `json:"value"`
				} `json:"rows"`
			}
			if err := json.Unmarshal(blkRaw, &body); err != nil {
				incomplete = true
				continue
			}
			var rows []chatmodel.ApprovalRow
			for _, row := range body.Rows {
				if totalItems >= maxApprovalPreviewItems {
					incomplete = true
					break
				}
				rows = append(rows, chatmodel.ApprovalRow{
					Label: strings.TrimSpace(row.Label),
					Value: strings.TrimSpace(row.Value),
				})
				totalItems++
			}
			blocks = append(blocks, chatmodel.ApprovalPreviewBlock{
				Type:  "fields",
				Label: label,
				Rows:  rows,
			})
		case "list":
			var body struct {
				Items []string `json:"items"`
			}
			if err := json.Unmarshal(blkRaw, &body); err != nil {
				incomplete = true
				continue
			}
			var items []string
			for _, it := range body.Items {
				if totalItems >= maxApprovalPreviewItems {
					incomplete = true
					break
				}
				items = append(items, strings.TrimSpace(it))
				totalItems++
			}
			blocks = append(blocks, chatmodel.ApprovalPreviewBlock{
				Type:  "list",
				Label: label,
				Items: items,
			})
		case "links":
			var body struct {
				Items []struct {
					Label string `json:"label"`
					URL   string `json:"url"`
				} `json:"items"`
			}
			if err := json.Unmarshal(blkRaw, &body); err != nil {
				incomplete = true
				continue
			}
			var links []chatmodel.ApprovalLink
			for _, ln := range body.Items {
				if totalItems >= maxApprovalPreviewItems {
					incomplete = true
					break
				}
				if !isValidHTTPSPreviewURL(ln.URL) {
					incomplete = true
					continue
				}
				links = append(links, chatmodel.ApprovalLink{
					Label: strings.TrimSpace(ln.Label),
					URL:   strings.TrimSpace(ln.URL),
				})
				totalItems++
			}
			blocks = append(blocks, chatmodel.ApprovalPreviewBlock{
				Type:  "links",
				Label: label,
				Links: links,
			})
		case "attachments":
			var body struct {
				Items []struct {
					Kind      string `json:"kind"`
					FileName  string `json:"file_name"`
					SizeBytes int64  `json:"size_bytes"`
				} `json:"items"`
			}
			if err := json.Unmarshal(blkRaw, &body); err != nil {
				incomplete = true
				continue
			}
			var atts []chatmodel.ApprovalAttachment
			for _, a := range body.Items {
				if totalItems >= maxApprovalPreviewItems {
					incomplete = true
					break
				}
				atts = append(atts, chatmodel.ApprovalAttachment{
					Kind:      strings.TrimSpace(a.Kind),
					FileName:  strings.TrimSpace(a.FileName),
					SizeBytes: a.SizeBytes,
				})
				totalItems++
			}
			blocks = append(blocks, chatmodel.ApprovalPreviewBlock{
				Type:        "attachments",
				Label:       label,
				Attachments: atts,
			})
		default:
			incomplete = true
		}
	}
	return blocks, footer, incomplete, truncated
}

func decodeStringField(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func decodeInt64Field(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int64(f)
	}
	return 0
}

func decodeBoolField(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}

// MuseApprovalOptions configures the in-memory MuseApprovalManager.
type MuseApprovalOptions struct {
	Now                func() time.Time
	DecideTimeout      time.Duration
	SentSettleDelay    time.Duration
	SettledRemoveDelay time.Duration
	ExpiredRemoveDelay time.Duration
	Emit               func(approval chatmodel.BotApproval, removed bool)
	SendDecide         func(ctx context.Context, data []byte, requestID string, tsMs int64) error
	RegisterPending    func(req pendingHatchReq)
	CancelPending      func(requestID string)
	RefreshSnapshot    func(ctx context.Context)
}

type approvalEntry struct {
	approval    chatmodel.BotApproval
	inFlight    bool
	refreshUsed bool
	expiryTimer *time.Timer
	sentTimer   *time.Timer
	removeTimer *time.Timer
	timeout     *time.Timer
	pendingReq  string
	contentGen  uint64
	decideGen   uint64
}

// MuseApprovalManager stores Muse HITL approval records strictly in memory per
// account, enforces the single-send decide lifecycle, and broadcasts changes.
type MuseApprovalManager struct {
	emitMu             sync.Mutex
	mu                 sync.Mutex
	now                func() time.Time
	decideTimeout      time.Duration
	sentSettleDelay    time.Duration
	settledRemoveDelay time.Duration
	expiredRemoveDelay time.Duration
	emit               func(approval chatmodel.BotApproval, removed bool)
	sendDecide         func(ctx context.Context, data []byte, requestID string, tsMs int64) error
	registerPending    func(req pendingHatchReq)
	cancelPending      func(requestID string)
	refreshSnapshot    func(ctx context.Context)

	entries      map[string]*approvalEntry
	order        []string
	settled      map[string]struct{}
	settledOrder []string
	nextGen      uint64
	closed       bool
}

func NewMuseApprovalManager(opts MuseApprovalOptions) *MuseApprovalManager {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	decideTimeout := opts.DecideTimeout
	if decideTimeout <= 0 {
		decideTimeout = defaultDecideTimeout
	}
	sentDelay := opts.SentSettleDelay
	if sentDelay <= 0 {
		sentDelay = defaultSentSettleDelay
	}
	settledDelay := opts.SettledRemoveDelay
	if settledDelay <= 0 {
		settledDelay = defaultSettledRemoveDelay
	}
	expiredDelay := opts.ExpiredRemoveDelay
	if expiredDelay <= 0 {
		expiredDelay = defaultExpiredRemoveDelay
	}
	emitFn := opts.Emit
	if emitFn == nil {
		emitFn = func(chatmodel.BotApproval, bool) {}
	}
	return &MuseApprovalManager{
		now:                nowFn,
		decideTimeout:      decideTimeout,
		sentSettleDelay:    sentDelay,
		settledRemoveDelay: settledDelay,
		expiredRemoveDelay: expiredDelay,
		emit:               emitFn,
		sendDecide:         opts.SendDecide,
		registerPending:    opts.RegisterPending,
		cancelPending:      opts.CancelPending,
		refreshSnapshot:    opts.RefreshSnapshot,
		entries:            make(map[string]*approvalEntry),
		settled:            make(map[string]struct{}),
	}
}

func (m *MuseApprovalManager) markSettledLocked(id string) {
	if _, exists := m.settled[id]; exists {
		return
	}
	m.settled[id] = struct{}{}
	m.settledOrder = append(m.settledOrder, id)
	for len(m.settledOrder) > maxSettledApprovals {
		oldest := m.settledOrder[0]
		m.settledOrder = m.settledOrder[1:]
		delete(m.settled, oldest)
	}
}

func stopEntryTimers(e *approvalEntry) {
	if e.expiryTimer != nil {
		e.expiryTimer.Stop()
		e.expiryTimer = nil
	}
	if e.sentTimer != nil {
		e.sentTimer.Stop()
		e.sentTimer = nil
	}
	if e.removeTimer != nil {
		e.removeTimer.Stop()
		e.removeTimer = nil
	}
	if e.timeout != nil {
		e.timeout.Stop()
		e.timeout = nil
	}
}

func (m *MuseApprovalManager) scheduleRemoveLocked(entry *approvalEntry, delay time.Duration, expectedState string) {
	if entry.removeTimer != nil {
		entry.removeTimer.Stop()
	}
	gen := entry.contentGen
	id := entry.approval.ID
	entry.removeTimer = time.AfterFunc(delay, func() { m.onRemoveTimer(id, gen, expectedState) })
}

// ApplyRecord ingests a decoded hitl.approval_record event payload.
// Returns (payloadType, decisionKind, outcome) for safe logging without private data.
func (m *MuseApprovalManager) ApplyRecord(raw json.RawMessage, chatID string) (string, string, string) {
	nowMs := m.now().UnixMilli()
	approval, isPending, visible, ok := decodeApprovalRecord(raw, chatID, nowMs)
	if !ok {
		return "-", "-", "invalid_payload"
	}
	pType := sanitizeLogToken(approval.PayloadType)
	dKind := sanitizeLogToken(approval.Decision)

	m.emitMu.Lock()
	defer m.emitMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return pType, dKind, "closed"
	}
	if isPending {
		if _, done := m.settled[approval.ID]; done {
			m.mu.Unlock()
			return pType, dKind, "replayed_settled"
		}
		if !visible {
			m.mu.Unlock()
			return pType, dKind, "hidden"
		}
		prev, exists := m.entries[approval.ID]
		if exists {
			// Keep an in-flight decision's decideGen/pendingReq/timeout and any
			// already-"sent" state/sentTimer untouched on content updates or replays.
			if prev.expiryTimer != nil {
				prev.expiryTimer.Stop()
				prev.expiryTimer = nil
			}
			wasExpired := prev.approval.State == "expired"
			keepSent := prev.approval.State == "sent"
			if prev.inFlight || keepSent {
				approval.State = prev.approval.State
				approval.Error = prev.approval.Error
			} else if approval.State == "pending" && prev.removeTimer != nil {
				prev.removeTimer.Stop()
				prev.removeTimer = nil
			}
			prev.approval = approval
			if !keepSent {
				prev.contentGen = m.nextGen
				m.nextGen++
			}
			if prev.approval.State == "pending" && approval.ExpiresAtMs > 0 {
				rem := time.Duration(approval.ExpiresAtMs-nowMs) * time.Millisecond
				if rem <= 0 {
					prev.approval.State = "expired"
					m.scheduleRemoveLocked(prev, m.expiredRemoveDelay, "expired")
				} else {
					gen := prev.contentGen
					id := approval.ID
					prev.expiryTimer = time.AfterFunc(rem, func() { m.onExpire(id, gen) })
				}
			} else if prev.approval.State == "expired" && !wasExpired {
				m.scheduleRemoveLocked(prev, m.expiredRemoveDelay, "expired")
			} else if prev.approval.State == "expired" && prev.removeTimer == nil {
				m.scheduleRemoveLocked(prev, m.expiredRemoveDelay, "expired")
			}
			snapshot := prev.approval
			m.mu.Unlock()
			m.emit(snapshot, false)
			return pType, dKind, "updated"
		}
		entry := &approvalEntry{
			approval:   approval,
			contentGen: m.nextGen,
		}
		m.nextGen++
		if approval.ExpiresAtMs > 0 && approval.State == "pending" {
			rem := time.Duration(approval.ExpiresAtMs-nowMs) * time.Millisecond
			if rem <= 0 {
				entry.approval.State = "expired"
				m.scheduleRemoveLocked(entry, m.expiredRemoveDelay, "expired")
			} else {
				gen := entry.contentGen
				id := approval.ID
				entry.expiryTimer = time.AfterFunc(rem, func() { m.onExpire(id, gen) })
			}
		} else if entry.approval.State == "expired" {
			m.scheduleRemoveLocked(entry, m.expiredRemoveDelay, "expired")
		}
		m.entries[approval.ID] = entry
		m.order = append(m.order, approval.ID)
		snapshot := entry.approval
		m.mu.Unlock()
		m.emit(snapshot, false)
		if snapshot.DenyOnly {
			return pType, dKind, "pending_deny_only"
		}
		if len(snapshot.Options) == 0 {
			return pType, dKind, "pending_no_options"
		}
		return pType, dKind, "pending"
	}

	// Terminal record: remember settled ID so replays cannot resurrect it.
	// Keep the settled card visible briefly with its outcome label, then emit removed=true.
	m.markSettledLocked(approval.ID)
	if prev, exists := m.entries[approval.ID]; exists {
		if prev.pendingReq != "" && m.cancelPending != nil {
			m.cancelPending(prev.pendingReq)
		}
		stopEntryTimers(prev)
		prev.inFlight = false
		prev.pendingReq = ""
		prev.decideGen = m.nextGen
		m.nextGen++
		prev.contentGen = m.nextGen
		m.nextGen++
		prev.approval.State = "settled"
		prev.approval.Decision = approval.Decision
		prev.approval.OutcomeLabel = approval.OutcomeLabel
		prev.approval.Error = ""
		m.scheduleRemoveLocked(prev, m.settledRemoveDelay, "settled")
		snapshot := prev.approval
		m.mu.Unlock()
		m.emit(snapshot, false)
		return pType, dKind, "settled"
	}
	m.mu.Unlock()
	return pType, dKind, "settled_unknown"
}

func (m *MuseApprovalManager) removeOrderLocked(id string) {
	kept := m.order[:0]
	for _, existing := range m.order {
		if existing != id {
			kept = append(kept, existing)
		}
	}
	m.order = kept
}

func (m *MuseApprovalManager) onExpire(id string, contentGen uint64) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()

	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.contentGen != contentGen || m.closed {
		m.mu.Unlock()
		return
	}
	if entry.approval.State != "pending" && entry.approval.State != "sending" {
		m.mu.Unlock()
		return
	}
	entry.expiryTimer = nil
	entry.approval.State = "expired"
	entry.contentGen = m.nextGen
	m.nextGen++
	m.scheduleRemoveLocked(entry, m.expiredRemoveDelay, "expired")
	snapshot := entry.approval
	m.mu.Unlock()
	m.emit(snapshot, false)
}

func (m *MuseApprovalManager) onRemoveTimer(id string, contentGen uint64, expectedState string) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()

	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.contentGen != contentGen || entry.approval.State != expectedState || m.closed {
		m.mu.Unlock()
		return
	}
	stopEntryTimers(entry)
	snapshot := entry.approval
	delete(m.entries, id)
	m.removeOrderLocked(id)
	m.mu.Unlock()
	m.emit(snapshot, true)
}

// List returns all currently tracked approvals in arrival order.
func (m *MuseApprovalManager) List() []chatmodel.BotApproval {
	if m == nil {
		return []chatmodel.BotApproval{}
	}
	nowMs := m.now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]chatmodel.BotApproval, 0, len(m.order))
	for _, id := range m.order {
		entry, ok := m.entries[id]
		if !ok {
			continue
		}
		cp := entry.approval
		if cp.State == "pending" && cp.ExpiresAtMs > 0 && nowMs >= cp.ExpiresAtMs {
			cp.State = "expired"
		}
		out = append(out, cp)
	}
	return out
}

// Decide sends a user-initiated approval decision exactly once.
func (m *MuseApprovalManager) Decide(ctx context.Context, approvalID string, req chatmodel.ApprovalDecisionRequest) (chatmodel.BotApproval, error) {
	if m == nil {
		return chatmodel.BotApproval{}, ErrApprovalNotFound
	}
	decision := strings.TrimSpace(req.Decision)
	scope := strings.TrimSpace(req.NormalizedAlwaysScope())
	rev := req.NormalizedRevision()
	nowMs := m.now().UnixMilli()

	m.emitMu.Lock()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.emitMu.Unlock()
		return chatmodel.BotApproval{}, ErrApprovalNotPending
	}
	entry, ok := m.entries[approvalID]
	if !ok {
		m.mu.Unlock()
		m.emitMu.Unlock()
		return chatmodel.BotApproval{}, ErrApprovalNotFound
	}
	if entry.inFlight {
		snap := entry.approval
		m.mu.Unlock()
		m.emitMu.Unlock()
		return snap, ErrApprovalInFlight
	}
	if entry.approval.State != "pending" {
		snap := entry.approval
		state := snap.State
		m.mu.Unlock()
		m.emitMu.Unlock()
		if state == "expired" {
			return snap, ErrApprovalExpired
		}
		return snap, ErrApprovalNotPending
	}
	if entry.approval.ExpiresAtMs > 0 && nowMs >= entry.approval.ExpiresAtMs {
		if entry.expiryTimer != nil {
			entry.expiryTimer.Stop()
			entry.expiryTimer = nil
		}
		entry.approval.State = "expired"
		entry.contentGen = m.nextGen
		m.nextGen++
		m.scheduleRemoveLocked(entry, m.expiredRemoveDelay, "expired")
		snap := entry.approval
		m.mu.Unlock()
		m.emit(snap, false)
		m.emitMu.Unlock()
		return snap, ErrApprovalExpired
	}
	offered := false
	for _, opt := range entry.approval.Options {
		if opt.Kind == decision && opt.AlwaysScope == scope {
			offered = true
			break
		}
	}
	if !offered {
		snap := entry.approval
		m.mu.Unlock()
		m.emitMu.Unlock()
		return snap, ErrApprovalOptionDenied
	}
	if entry.approval.EditableMessageAvailable && isAllowDecisionKind(decision) {
		if rev == nil || *rev != entry.approval.MessageRevision {
			snap := entry.approval
			m.mu.Unlock()
			m.emitMu.Unlock()
			return snap, ErrApprovalRevConflict
		}
	}

	reqID := newUUIDv4()
	decideGen := m.nextGen
	m.nextGen++
	entry.decideGen = decideGen
	entry.inFlight = true
	entry.refreshUsed = false
	entry.pendingReq = reqID
	entry.approval.State = "sending"
	entry.approval.Error = ""
	if entry.timeout != nil {
		entry.timeout.Stop()
	}
	entry.timeout = time.AfterFunc(m.decideTimeout, func() { m.onDecideTimeout(approvalID, decideGen, reqID) })
	snap := entry.approval
	editable := entry.approval.EditableMessageAvailable
	pType := sanitizeLogToken(entry.approval.PayloadType)
	m.mu.Unlock()

	if m.registerPending != nil {
		m.registerPending(pendingHatchReq{
			requestID:  reqID,
			method:     "hitl.approval.decide",
			sentAt:     m.now(),
			approvalID: approvalID,
			decision:   decision,
			onResponse: func(env hatchEnvelope, res hatchResPayload, body hatchResBody) string {
				return m.handleDecideResponse(approvalID, decideGen, reqID, env, res, body)
			},
		})
	}
	m.emit(snap, false)
	m.emitMu.Unlock()

	params := map[string]interface{}{
		"approval_id": approvalID,
		"decision":    decision,
	}
	if scope != "" {
		params["always_scope"] = scope
	}
	if editable && isAllowDecisionKind(decision) && rev != nil {
		params["expected_message_revision"] = *rev
	}
	body, _ := json.Marshal(map[string]interface{}{
		"version": hatchVersion,
		"type":    "req",
		"payload": map[string]interface{}{
			"method": "hitl.approval.decide",
			"params": params,
		},
	})

	if m.sendDecide == nil {
		snap = m.failDecideSend(approvalID, decideGen, reqID, "Could not send decision", false)
		fmt.Printf("[MUSE_META] event=hitl.approval.decide type=%s kind=%s outcome=send_error\n", pType, sanitizeLogToken(decision))
		return snap, ErrApprovalSendFailed
	}
	if err := m.sendDecide(ctx, body, reqID, nowMs); err != nil {
		if isDefinitelyNotSent(err) {
			snap = m.failDecideSend(approvalID, decideGen, reqID, "Could not send decision", false)
			fmt.Printf("[MUSE_META] event=hitl.approval.decide type=%s kind=%s outcome=send_error\n", pType, sanitizeLogToken(decision))
			return snap, ErrApprovalSendFailed
		}
		snap = m.failDecideSend(approvalID, decideGen, reqID, "Result unknown. Refreshing status...", true)
		fmt.Printf("[MUSE_META] event=hitl.approval.decide type=%s kind=%s outcome=send_unknown\n", pType, sanitizeLogToken(decision))
		return snap, ErrApprovalSendUnknown
	}
	fmt.Printf("[MUSE_META] event=hitl.approval.decide type=%s kind=%s outcome=sent\n", pType, sanitizeLogToken(decision))
	return snap, nil
}

func (m *MuseApprovalManager) failDecideSend(id string, decideGen uint64, reqID, msg string, refresh bool) chatmodel.BotApproval {
	if m.cancelPending != nil {
		m.cancelPending(reqID)
	}
	m.emitMu.Lock()
	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.decideGen != decideGen || entry.pendingReq != reqID || m.closed {
		var zero chatmodel.BotApproval
		if ok {
			zero = entry.approval
		}
		m.mu.Unlock()
		m.emitMu.Unlock()
		return zero
	}
	if entry.timeout != nil {
		entry.timeout.Stop()
		entry.timeout = nil
	}
	entry.inFlight = false
	entry.pendingReq = ""
	entry.approval.State = "pending"
	entry.approval.Error = msg
	shouldRefresh := false
	if refresh && !entry.refreshUsed {
		entry.refreshUsed = true
		shouldRefresh = true
	}
	snap := entry.approval
	m.mu.Unlock()
	m.emit(snap, false)
	m.emitMu.Unlock()

	if shouldRefresh && m.refreshSnapshot != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			m.refreshSnapshot(ctx)
		}()
	}
	return snap
}

func (m *MuseApprovalManager) handleDecideResponse(id string, decideGen uint64, reqID string, env hatchEnvelope, res hatchResPayload, body hatchResBody) string {
	m.emitMu.Lock()
	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.decideGen != decideGen || entry.pendingReq != reqID || m.closed {
		m.mu.Unlock()
		m.emitMu.Unlock()
		return "stale_decide_res"
	}
	if entry.timeout != nil {
		entry.timeout.Stop()
		entry.timeout = nil
	}
	entry.inFlight = false
	entry.pendingReq = ""
	shouldRefresh := false

	outcome := "error"
	if res.BodyEncoding != "" {
		entry.approval.State = "pending"
		entry.approval.Error = "Could not read response"
		outcome = "unsupported_encoding"
	} else if env.Status == "ok" && res.Method == "hitl.approval.decide" {
		if entry.expiryTimer != nil {
			entry.expiryTimer.Stop()
			entry.expiryTimer = nil
		}
		if entry.removeTimer != nil {
			entry.removeTimer.Stop()
			entry.removeTimer = nil
		}
		entry.approval.State = "sent"
		entry.approval.Error = ""
		entry.contentGen = m.nextGen
		m.nextGen++
		settleGen := entry.contentGen
		entry.sentTimer = time.AfterFunc(m.sentSettleDelay, func() { m.onSentSettle(id, settleGen) })
		outcome = "ok"
	} else {
		errCode := strings.TrimSpace(res.ErrorCode)
		if errCode == "" {
			errCode = strings.TrimSpace(body.ErrorCode)
		}
		entry.approval.State = "pending"
		if errCode == "message_revision_conflict" {
			entry.approval.Error = "This request changed. Refreshing details..."
			outcome = "message_revision_conflict"
			if !entry.refreshUsed {
				entry.refreshUsed = true
				shouldRefresh = true
			}
		} else {
			entry.approval.Error = "Decision was rejected. Try again."
			if errCode != "" {
				outcome = "error:" + sanitizeLogToken(errCode)
			}
		}
	}
	snap := entry.approval
	m.mu.Unlock()
	m.emit(snap, false)
	m.emitMu.Unlock()

	if shouldRefresh && m.refreshSnapshot != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			m.refreshSnapshot(ctx)
		}()
	}
	return outcome
}

func (m *MuseApprovalManager) onSentSettle(id string, contentGen uint64) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()
	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.contentGen != contentGen || entry.approval.State != "sent" || m.closed {
		m.mu.Unlock()
		return
	}
	stopEntryTimers(entry)
	// Do NOT mark as settled here: we only know the server accepted the request.
	// If Muse later replays the approval as pending, the user must see it again.
	snap := entry.approval
	delete(m.entries, id)
	m.removeOrderLocked(id)
	m.mu.Unlock()
	m.emit(snap, true)
}

func (m *MuseApprovalManager) onDecideTimeout(id string, decideGen uint64, reqID string) {
	if m.cancelPending != nil {
		m.cancelPending(reqID)
	}
	m.emitMu.Lock()
	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok || entry.decideGen != decideGen || !entry.inFlight || entry.pendingReq != reqID || m.closed {
		m.mu.Unlock()
		m.emitMu.Unlock()
		return
	}
	entry.timeout = nil
	entry.inFlight = false
	entry.pendingReq = ""
	entry.approval.State = "pending"
	entry.approval.Error = "Result unknown. Refreshing status..."
	shouldRefresh := false
	if !entry.refreshUsed {
		entry.refreshUsed = true
		shouldRefresh = true
	}
	snap := entry.approval
	m.mu.Unlock()
	m.emit(snap, false)
	m.emitMu.Unlock()

	fmt.Printf("[MUSE_META] event=hitl.approval.decide type=%s kind=- outcome=timeout\n", sanitizeLogToken(snap.PayloadType))
	if shouldRefresh && m.refreshSnapshot != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			m.refreshSnapshot(ctx)
		}()
	}
}

// Reset clears all in-memory approvals and settled IDs on logout or account switch.
func (m *MuseApprovalManager) Reset() {
	m.reset(false)
}

// Shutdown permanently stops all approval timers on process exit.
func (m *MuseApprovalManager) Shutdown() {
	m.reset(true)
}

func (m *MuseApprovalManager) reset(closeMgr bool) {
	m.emitMu.Lock()
	defer m.emitMu.Unlock()
	m.mu.Lock()
	if closeMgr {
		m.closed = true
	}
	var removed []chatmodel.BotApproval
	for _, entry := range m.entries {
		if entry.pendingReq != "" && m.cancelPending != nil {
			m.cancelPending(entry.pendingReq)
		}
		stopEntryTimers(entry)
		removed = append(removed, entry.approval)
	}
	m.entries = make(map[string]*approvalEntry)
	m.order = nil
	m.settled = make(map[string]struct{})
	m.settledOrder = nil
	m.mu.Unlock()

	for _, a := range removed {
		m.emit(a, true)
	}
}

// Ensure type references compile.
var _ = waTypes.MuseJID
