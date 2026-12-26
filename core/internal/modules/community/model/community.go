package model

type CommunityGroup struct {
	JID              string `json:"jid"`
	Name             string `json:"name"`
	IsAnnouncement   bool   `json:"isAnnouncement"`
	Joined           bool   `json:"joined"`
	ReadOnly         bool   `json:"readOnly"`
	ParticipantCount int    `json:"participantCount,omitempty"`
}

type Community struct {
	JID             string           `json:"jid"`
	Name            string           `json:"name"`
	Description     string           `json:"description,omitempty"`
	Avatar          string           `json:"avatar,omitempty"`
	OwnRole         string           `json:"ownRole"`
	AnnouncementJID string           `json:"announcementJid"`
	Groups          []CommunityGroup `json:"groups"`
}
