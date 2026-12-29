package model

// ReactionEntry aggregates everyone who reacted with one emoji.
type ReactionEntry struct {
	Emoji   string   `json:"emoji"`
	Senders []string `json:"senders"`
}

type PollOption struct {
	Name string `json:"name"`
}

type PollMeta struct {
	Question    string       `json:"question"`
	Options     []PollOption `json:"options"`
	MultiSelect bool         `json:"multiSelect"`
	// Votes maps sender JID -> option names they voted for.
	Votes map[string][]string `json:"votes,omitempty"`
}

type LocationMeta struct {
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Name         string  `json:"name,omitempty"`
	Address      string  `json:"address,omitempty"`
	Live         bool    `json:"live,omitempty"`
	ThumbnailURL string  `json:"thumbnailUrl,omitempty"`
}

type ContactEntry struct {
	DisplayName string `json:"displayName"`
	VCard       string `json:"vcard,omitempty"`
}

type ContactMeta struct {
	DisplayName string         `json:"displayName,omitempty"`
	Contacts    []ContactEntry `json:"contacts,omitempty"`
}

type ViewOnceMeta struct {
	MediaType string `json:"mediaType"`
	Viewed    bool   `json:"viewed"`
}

type LinkPreviewMeta struct {
	URL          string `json:"url"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	ThumbnailURL string `json:"thumbnailUrl,omitempty"`
}

type AlbumItemMeta struct {
	MsgID     string `json:"msgId"`
	MediaURL  string `json:"mediaUrl"`
	MediaType string `json:"mediaType"` // "image" | "video"
	Thumbnail string `json:"thumbnail,omitempty"`
	Caption   string `json:"caption,omitempty"`
}

type AlbumMeta struct {
	Items []AlbumItemMeta `json:"items"`
}

type InteractiveRowMeta struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type InteractiveSectionMeta struct {
	Title string               `json:"title,omitempty"`
	Rows  []InteractiveRowMeta `json:"rows"`
}

type InteractiveButtonMeta struct {
	Type     string                   `json:"type"` // "quick_reply" | "cta_url" | "cta_copy" | "single_select"
	ID       string                   `json:"id,omitempty"`
	Text     string                   `json:"text"`
	URL      string                   `json:"url,omitempty"`
	CopyCode string                   `json:"copyCode,omitempty"`
	Sections []InteractiveSectionMeta `json:"sections,omitempty"`
}

type InteractiveCardMeta struct {
	HeaderMediaURL  string                  `json:"headerMediaUrl,omitempty"`
	HeaderMediaType string                  `json:"headerMediaType,omitempty"` // "image" | "video"
	Title           string                  `json:"title,omitempty"`
	Body            string                  `json:"body,omitempty"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons"`
}

type InteractiveMeta struct {
	Kind            string                  `json:"kind"` // "buttons" | "list" | "carousel"
	HeaderTitle     string                  `json:"headerTitle,omitempty"`
	HeaderMediaURL  string                  `json:"headerMediaUrl,omitempty"`
	HeaderMediaType string                  `json:"headerMediaType,omitempty"`
	Body            string                  `json:"body"`
	Footer          string                  `json:"footer,omitempty"`
	Buttons         []InteractiveButtonMeta `json:"buttons,omitempty"`
	Cards           []InteractiveCardMeta   `json:"cards,omitempty"`
}

// MessageExtra carries type-specific metadata for poll/location/contact/
// view-once/gif/link-preview messages.
// MessageEdit is one earlier version of an edited message.
type MessageEdit struct {
	Content string `json:"content"`
	// Timestamp is when this version was written, in milliseconds.
	Timestamp int64 `json:"timestamp"`
}

type MessageExtra struct {
	// Edits holds the versions before the current one, oldest first; the
	// message's content is always the latest. EditedAt is when it was last edited.
	Edits        []MessageEdit     `json:"edits,omitempty"`
	EditedAt     int64             `json:"editedAt,omitempty"`
	Poll         *PollMeta         `json:"poll,omitempty"`
	Location     *LocationMeta     `json:"location,omitempty"`
	Contact      *ContactMeta      `json:"contact,omitempty"`
	ViewOnce     *ViewOnceMeta     `json:"viewOnce,omitempty"`
	GIF          bool              `json:"gif,omitempty"`
	LinkPreview  *LinkPreviewMeta  `json:"linkPreview,omitempty"`
	Mentions     []string          `json:"mentions,omitempty"`
	MentionNames map[string]string `json:"mentionNames,omitempty"`
	// MentionChats maps each mentioned JID to the one-to-one chat JID to open
	// for it (a LID resolved to its phone number when known).
	MentionChats map[string]string `json:"mentionChats,omitempty"`
	MentionsMe   bool              `json:"mentionsMe,omitempty"`
	// Disappearing is set on messages sent inside a chat with a disappearing
	// timer. The message is kept here even after WhatsApp removes it on phones.
	Disappearing *DisappearingMeta `json:"disappearing,omitempty"`
	// StatusReply is set on messages that reply to a status (story).
	StatusReply *StatusReplyMeta `json:"statusReply,omitempty"`
	// Thumbnail is the media URL of a video's preview picture (the JPEG
	// WhatsApp sends inside the message).
	Thumbnail string `json:"thumbnail,omitempty"`
	// StickerAudioURL and StickerAudioDuration are set on sound stickers
	// (AudioStickerMessage / StickerMessage with embedded AudioMessage).
	StickerAudioURL      string           `json:"stickerAudioUrl,omitempty"`
	StickerAudioDuration uint32           `json:"stickerAudioDuration,omitempty"`
	Album                *AlbumMeta       `json:"album,omitempty"`
	Interactive          *InteractiveMeta `json:"interactive,omitempty"`
	AI                   *AIResponseMeta  `json:"ai,omitempty"`
}

// DisappearingMeta records the disappearing timer a message was sent under.
// ExpiresAt is Unix milliseconds.
type DisappearingMeta struct {
	Seconds   uint32 `json:"seconds"`
	ExpiresAt int64  `json:"expiresAt"`
}

// StatusReplyMeta is a snapshot of the status a message replied to, so the
// quote survives after the status itself expires.
type StatusReplyMeta struct {
	StatusID string `json:"statusId"`
	Sender   string `json:"sender,omitempty"`
	Type     string `json:"type,omitempty"`
	Content  string `json:"content,omitempty"`
	MediaURL string `json:"mediaUrl,omitempty"`
}

// MessageReceipt records what WhatsApp reported about one recipient (a group
// member, or the contact in a private chat) and an outgoing message. Timestamps are Unix milliseconds; 0 means the event
// has not been reported. A read implies a delivery, so DeliveredAt is never 0
// when ReadAt is set.
type MessageReceipt struct {
	MessageID   string `json:"messageId"`
	ChatID      string `json:"chatId"`
	JID         string `json:"jid"`
	DeliveredAt int64  `json:"deliveredAt"`
	ReadAt      int64  `json:"readAt"`
}

type Message struct {
	ID          string          `json:"id"`
	ChatID      string          `json:"chatId"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	Content     string          `json:"content"`
	Timestamp   int64           `json:"timestamp"`
	Status      string          `json:"status"`
	Type        string          `json:"type"`
	MediaURL    string          `json:"mediaUrl,omitempty"`
	IsAutomatic bool            `json:"isAutomatic"`
	SenderName  string          `json:"senderName,omitempty"`
	ChatName    string          `json:"chatName,omitempty"`
	ReplyToID   string          `json:"replyToId,omitempty"`
	Forwarded   bool            `json:"forwarded,omitempty"`
	Reactions   []ReactionEntry `json:"reactions,omitempty"`
	Extra       *MessageExtra   `json:"extra,omitempty"`
	// Starred is derived from message_stars, never written through SaveMessage.
	Starred bool `json:"starred,omitempty"`
	// RevokedAt (Unix ms) is set when the sender deleted the message for
	// everyone. The message stays stored and readable here; it is derived from
	// message_revocations, never written through SaveMessage.
	RevokedAt int64 `json:"revokedAt,omitempty"`
	// RawProto is the serialized waE2E.Message of incoming messages; kept for
	// lossless forwarding. Not exposed over JSON.
	RawProto []byte `json:"-"`
	// RawWeb is the serialized waWeb.WebMessageInfo of a media message: what
	// downloading its file later needs (the same as history messages keep).
	RawWeb []byte `json:"-"`
}

type Chat struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Avatar            string `json:"avatar"`
	LastMsg           string `json:"lastMsg"`
	LastTime          int64  `json:"lastTime"`
	LastMessageID     string `json:"lastMessageId,omitempty"`
	LastMessageStatus string `json:"lastMessageStatus,omitempty"`
	LastMessageFromMe bool   `json:"lastMessageFromMe,omitempty"`
	Unread            int    `json:"unread"`
	IsActive          bool   `json:"isActive"`
	IsGroup           bool   `json:"isGroup"`
	Archived          bool   `json:"archived"`
	PinnedAt          *int64 `json:"pinnedAt"`
	MuteMode          string `json:"muteMode"`
	MutedUntil        *int64 `json:"mutedUntil"`
	HasUnreadMention  bool   `json:"hasUnreadMention"`
	// DisappearingSecs is the chat's disappearing-messages timer (0 = off).
	DisappearingSecs uint32 `json:"disappearingSecs,omitempty"`
	// CommunityJID and CommunityName are the community a group is linked to.
	CommunityJID  string `json:"communityJid,omitempty"`
	CommunityName string `json:"communityName,omitempty"`
	// IsAnnouncement marks a community's announcement group.
	IsAnnouncement bool `json:"isAnnouncement,omitempty"`
	// ReadOnly is set when only admins may post and this account is not one.
	ReadOnly bool `json:"readOnly,omitempty"`
	// Bot identifies a WhatsApp AI assistant chat: "muse", "meta_ai", or "other".
	// Omitted for normal human and group chats.
	Bot string `json:"bot,omitempty"`
}

type Contact struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	JID    string `json:"jid"`
	Avatar string `json:"avatar"`
	About  string `json:"about,omitempty"`
}

// IncomingRef pairs a received message's ID with its sender.
type IncomingRef struct {
	ID     string
	Sender string
}

// ReceiptKind is the stage of a per-participant group receipt.
type ReceiptKind int

const (
	ReceiptDelivered ReceiptKind = iota
	ReceiptRead
)

// MessageStatusRow is a stored message id with its chat and tick status.
type MessageStatusRow struct {
	ID     string
	ChatID string
	Status string
}

// MediaTypes are the message types that carry a downloadable file.
var MediaTypes = []string{"image", "video", "gif", "sticker", "document", "audio", "ptt"}

// LiveMediaRow is a received media message without a file and without the
// descriptor needed to fetch it, but with its original proto.
type LiveMediaRow struct {
	ID, ChatID, SenderID string
	Timestamp            int64
	Proto                []byte
}
