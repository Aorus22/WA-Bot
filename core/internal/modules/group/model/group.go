package model

import chatmodel "wa-bot/internal/modules/chat/model"

type Group struct {
	JID          string
	Name         string
	Participants []*Participant
}

type Participant struct {
	JID string
	LID string
}

// GroupParticipantInfo is one member entry in the cached group state.
type GroupParticipantInfo struct {
	JID          string `json:"jid"`
	Name         string `json:"name,omitempty"`
	IsAdmin      bool   `json:"isAdmin"`
	IsSuperAdmin bool   `json:"isSuperAdmin,omitempty"`
}

// GroupCache mirrors a whatsmeow GroupInfo for serving member lists and
// settings without hitting the WhatsApp servers on every render.
type GroupCache struct {
	JID              string                 `json:"jid"`
	Name             string                 `json:"name"`
	Description      string                 `json:"description,omitempty"`
	Owner            string                 `json:"owner,omitempty"`
	Locked           bool                   `json:"locked"`
	Announce         bool                   `json:"announce"`
	JoinApproval     bool                   `json:"joinApproval"`
	MemberAddMode    string                 `json:"memberAddMode,omitempty"`
	OwnRole          string                 `json:"ownRole"` // "superadmin" | "admin" | "member" | ""
	IsCommunity      bool                   `json:"isCommunity,omitempty"`
	IsAnnouncement   bool                   `json:"isAnnouncement,omitempty"`
	CommunityJID     string                 `json:"communityJid,omitempty"`
	ParticipantCount int                    `json:"participantCount"`
	Participants     []GroupParticipantInfo `json:"participants"`
	// MentionBots lists AI assistants that can be @-mentioned inline in this group.
	// Populated dynamically at API/WS time (never persisted in group_cache).
	MentionBots []chatmodel.MentionBot `json:"mentionBots,omitempty"`
	UpdatedAt   int64                  `json:"updatedAt"`
}

// GroupKind says how a group relates to a community.
type GroupKind struct {
	IsCommunity     bool
	IsAnnouncement  bool
	AnnouncementJID string // where posts to a community go
	ReadOnly        bool   // only admins may post and this account is not one
}
