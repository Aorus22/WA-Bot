package model

// BotApproval represents an in-memory Muse human-in-the-loop approval request.
// Approval content is never persisted to SQLite or forwarded to automation.
type BotApproval struct {
	ID                       string                 `json:"approvalId"`
	ChatID                   string                 `json:"chatId"`
	ThreadID                 string                 `json:"threadId,omitempty"`
	State                    string                 `json:"state"`
	Decision                 string                 `json:"decision,omitempty"`
	OutcomeLabel             string                 `json:"outcomeLabel,omitempty"`
	Error                    string                 `json:"error,omitempty"`
	IsExclusive              bool                   `json:"isExclusive,omitempty"`
	RequestedAtMs            int64                  `json:"requestedAtMs,omitempty"`
	ExpiresAtMs              int64                  `json:"expiresAtMs,omitempty"`
	EditableMessageAvailable bool                   `json:"editableMessageAvailable,omitempty"`
	MessageRevision          int                    `json:"messageRevision"`
	PayloadType              string                 `json:"payloadType,omitempty"`
	PresentationKind         string                 `json:"presentationKind,omitempty"`
	Title                    string                 `json:"title,omitempty"`
	Question                 string                 `json:"question,omitempty"`
	PurposeSummary           string                 `json:"purposeSummary,omitempty"`
	SummaryTitle             string                 `json:"summaryTitle,omitempty"`
	ReviewText               string                 `json:"reviewText,omitempty"`
	PermissionCaption        string                 `json:"permissionCaption,omitempty"`
	AttentionLabel           string                 `json:"attentionLabel,omitempty"`
	AttentionMode            string                 `json:"attentionMode,omitempty"`
	RichExplanation          string                 `json:"richExplanation,omitempty"`
	ScopeSummary             string                 `json:"scopeSummary,omitempty"`
	Footer                   string                 `json:"footer,omitempty"`
	IconKey                  string                 `json:"iconKey,omitempty"`
	Host                     string                 `json:"host,omitempty"`
	Method                   string                 `json:"method,omitempty"`
	PolicySubject            string                 `json:"policySubject,omitempty"`
	PayloadPreview           string                 `json:"payloadPreview,omitempty"`
	DetailRows               []ApprovalRow          `json:"detailRows,omitempty"`
	PreviewBlocks            []ApprovalPreviewBlock `json:"previewBlocks,omitempty"`
	Options                  []ApprovalOption       `json:"options"`
	DenyOnly                 bool                   `json:"denyOnly,omitempty"`
	DenyOnlyReason           string                 `json:"denyOnlyReason,omitempty"`
}

// ApprovalOption is one offered decision button (allow/deny).
type ApprovalOption struct {
	Kind        string `json:"kind"`
	LabelText   string `json:"labelText"`
	AlwaysScope string `json:"alwaysScope,omitempty"`
}

// ApprovalRow is a plain-text label/value detail row.
type ApprovalRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ApprovalPreviewBlock is one decoded block of request_preview_document.
// Type is one of: "fields", "text", "list", "links", "attachments".
type ApprovalPreviewBlock struct {
	Type        string               `json:"type"`
	Label       string               `json:"label,omitempty"`
	Text        string               `json:"text,omitempty"`
	Rows        []ApprovalRow        `json:"rows,omitempty"`
	Items       []string             `json:"items,omitempty"`
	Links       []ApprovalLink       `json:"links,omitempty"`
	Attachments []ApprovalAttachment `json:"attachments,omitempty"`
}

// ApprovalLink displays a full URL as plain text (never auto-opened).
type ApprovalLink struct {
	Label string `json:"label,omitempty"`
	URL   string `json:"url"`
}

// ApprovalAttachment describes a file referenced by a preview block.
type ApprovalAttachment struct {
	Kind      string `json:"kind,omitempty"`
	FileName  string `json:"fileName,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

// ApprovalDecisionRequest is the body of POST /api/approvals/{id}/decide.
// Accepts camelCase or snake_case fields for convenience.
type ApprovalDecisionRequest struct {
	Decision        string `json:"decision"`
	AlwaysScope     string `json:"alwaysScope"`
	AlwaysScopeAlt  string `json:"always_scope"`
	MessageRevision *int   `json:"messageRevision"`
	RevisionAlt     *int   `json:"message_revision"`
}

// NormalizedAlwaysScope returns whichever scope alias was populated.
func (r ApprovalDecisionRequest) NormalizedAlwaysScope() string {
	if r.AlwaysScope != "" {
		return r.AlwaysScope
	}
	return r.AlwaysScopeAlt
}

// NormalizedRevision returns whichever revision alias was populated.
func (r ApprovalDecisionRequest) NormalizedRevision() *int {
	if r.MessageRevision != nil {
		return r.MessageRevision
	}
	return r.RevisionAlt
}
