package model

import (
	"strings"

	waTypes "go.mau.fi/whatsmeow/types"
)

// Canonical assistant/bot identifiers shared across chats (chat.bot),
// structured AI responses (extra.ai.assistant), and group mentionBots.
const (
	BotMuse   = "muse"
	BotMetaAI = "meta_ai"
	BotOther  = "other"
)

// MentionBot describes a WhatsApp AI assistant that can be invoked inline in
// group chats. Sent to clients dynamically so clients never hardcode bot JIDs.
type MentionBot struct {
	JID  string `json:"jid"`
	Name string `json:"name"`
	Bot  string `json:"bot"`
}

// BotShortcut describes a floating assistant shortcut (Muse / Meta AI) exposed
// by GET /api/bots so clients never hardcode bot JIDs.
type BotShortcut struct {
	JID     string `json:"jid"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Avatar  string `json:"avatar,omitempty"`
	HasChat bool   `json:"hasChat"`
	Version int64  `json:"version,omitempty"`
}

// NamedBotDefault pairs a known assistant JID with its default display name.
type NamedBotDefault struct {
	JID  string
	Name string
}

// NamedBotDefaults returns the known Meta AI assistants and their canonical
// display names. Single source of truth for naming and repair.
func NamedBotDefaults() []NamedBotDefault {
	return []NamedBotDefault{
		{JID: waTypes.MuseJID.String(), Name: "Muse"},
		{JID: waTypes.NewMetaAIJID.String(), Name: "Meta AI"},
		{JID: waTypes.MetaAIJID.String(), Name: "Meta AI"},
	}
}

// InlineMentionBots returns the bots offered in group @-mention pickers.
func InlineMentionBots() []MentionBot {
	return []MentionBot{
		{JID: waTypes.NewMetaAIJID.String(), Name: "Meta AI", Bot: BotMetaAI},
	}
}

// BotKind maps a WhatsApp JID string to "muse", "meta_ai", "other", or "" for
// normal human/group chats. Uses whatsmeow's constants and JID.IsBot().
func BotKind(jidStr string) string {
	jid, err := waTypes.ParseJID(strings.TrimSpace(jidStr))
	if err != nil {
		return ""
	}
	return BotKindFromJID(jid)
}

// BotKindFromJID maps a parsed WhatsApp JID to "muse", "meta_ai", "other", or "".
func BotKindFromJID(jid waTypes.JID) string {
	jid = jid.ToNonAD()
	switch jid {
	case waTypes.MuseJID:
		return BotMuse
	case waTypes.NewMetaAIJID, waTypes.MetaAIJID:
		return BotMetaAI
	}
	if jid.IsBot() {
		return BotOther
	}
	return ""
}

// BotKindFromJIDs returns the assistant kind for a rich AI response given its
// sender and chat JIDs, falling back to "other" when neither is a bot JID
// (for example, an AI answer forwarded inside a human chat).
func BotKindFromJIDs(sender, chat waTypes.JID) string {
	if kind := BotKindFromJID(sender); kind != "" {
		return kind
	}
	if kind := BotKindFromJID(chat); kind != "" {
		return kind
	}
	return BotOther
}

// BotDisplayName returns the canonical display name for Muse or Meta AI, or ""
// for any other JID (including unknown bots).
func BotDisplayName(jidStr string) string {
	switch BotKind(jidStr) {
	case BotMuse:
		return "Muse"
	case BotMetaAI:
		return "Meta AI"
	default:
		return ""
	}
}

// IsBotJID reports whether jidStr belongs to a WhatsApp bot account.
func IsBotJID(jidStr string) bool {
	return BotKind(jidStr) != ""
}

// AIResponseMeta describes a structured response from Meta's AI assistants
// (Muse, Meta AI) parsed from waE2E.Message.RichResponseMessage.
type AIResponseMeta struct {
	AudioURL string `json:"audioUrl,omitempty"`
	// Assistant identifies the assistant: "muse", "meta_ai", or "other".
	Assistant string `json:"assistant"`
	// ResponseID is the unified response_id when present.
	ResponseID string `json:"responseId,omitempty"`
	// Streaming is true while the answer is still being written.
	Streaming bool `json:"streaming,omitempty"`
	// Final is true once a "last" or "full" stream update has been received.
	Final bool `json:"final,omitempty"`
	// VersionTS is the edit/message timestamp (Unix ms) of the newest applied chunk,
	// used to ignore late out-of-order stream updates.
	VersionTS int64 `json:"versionTs,omitempty"`
	// Blocks are the ordered content sections extracted from unified_response.
	Blocks []AIBlock `json:"blocks"`
}

// AIBlock is one ordered section or primitive of an AIResponseMeta.
// Type is one of: "markdown", "code", "table", "latex", "images", "sources", "status", "divider".
type AIBlock struct {
	Type       string       `json:"type"`
	Text       string       `json:"text,omitempty"`
	Language   string       `json:"language,omitempty"`
	Code       string       `json:"code,omitempty"`
	Rows       []AITableRow `json:"rows,omitempty"`
	Latex      string       `json:"latex,omitempty"`
	Images     []AIImage    `json:"images,omitempty"`
	Sources    []AISource   `json:"sources,omitempty"`
	Title      string       `json:"title,omitempty"`
	InProgress bool         `json:"inProgress,omitempty"`
}

// AITableRow is one row of a GenATableUXPrimitive.
type AITableRow struct {
	Cells    []string `json:"cells"`
	IsHeader bool     `json:"isHeader,omitempty"`
}

// AIImage is an image inside a rich AI response. URL points to local storage
// (/media/...) once downloaded; expiring remote URLs are never exposed here.
type AIImage struct {
	URL         string `json:"url,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
	ContentHash string `json:"contentHash,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusText  string `json:"statusText,omitempty"`
	ImagineType string `json:"imagineType,omitempty"`
	Failed      bool   `json:"failed,omitempty"`
}

// AISource is a web citation from GenAISearchResultPrimitive.
// Favicon URLs are intentionally excluded so clients never leak queries to Google.
type AISource struct {
	Name     string `json:"name,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	URL      string `json:"url"`
}
