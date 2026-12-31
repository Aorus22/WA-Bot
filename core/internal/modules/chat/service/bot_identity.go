package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	waTypes "go.mau.fi/whatsmeow/types"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	settingsmodel "wa-bot/internal/modules/settings/model"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/whatsapp"
)

// BotIdentityService resolves Muse's effective name and avatar (honoring the
// user's saved address-book name and the muse_custom_identity setting) and
// builds the bot shortcut list consumed by both clients.
type BotIdentityService struct {
	mu               sync.RWMutex
	client           *whatsapp.WhatsAppClient
	msgRepo          *chatrepo.MessageStore
	settingsRepo     settingsrepo.Repository
	invalidateAvatar func(jid string)
	settingEpoch     int64
}

func NewBotIdentityService(
	client *whatsapp.WhatsAppClient,
	msgRepo *chatrepo.MessageStore,
	settingsRepo settingsrepo.Repository,
) *BotIdentityService {
	return &BotIdentityService{
		client:       client,
		msgRepo:      msgRepo,
		settingsRepo: settingsRepo,
	}
}

func (s *BotIdentityService) SetAvatarInvalidator(fn func(jid string)) {
	s.mu.Lock()
	s.invalidateAvatar = fn
	s.mu.Unlock()
}

// BumpSettingEpoch invalidates avatar cache entries and advances the version
// suffix attached to Muse avatar URLs when the muse_custom_identity setting changes.
func (s *BotIdentityService) BumpSettingEpoch() {
	s.mu.Lock()
	s.settingEpoch++
	fn := s.invalidateAvatar
	s.mu.Unlock()
	if fn != nil {
		fn(waTypes.MuseJID.String())
	}
}

// InvalidateMuseAvatar clears any cached avatar entry for Muse.
func (s *BotIdentityService) InvalidateMuseAvatar() {
	s.mu.RLock()
	fn := s.invalidateAvatar
	s.mu.RUnlock()
	if fn != nil {
		fn(waTypes.MuseJID.String())
	}
}

// MuseCustomEnabled reports whether custom Muse name & photo display is on.
// Default is false: only the exact value "true" turns it on.
func (s *BotIdentityService) MuseCustomEnabled(ctx context.Context) bool {
	if s == nil || s.settingsRepo == nil {
		return false
	}
	val, err := s.settingsRepo.Get(ctx, settingsmodel.SettingMuseCustomIdentity)
	if err != nil {
		return false
	}
	return val == "true"
}

// MuseAnimateEnabled reports whether animated Muse avatar display is on.
// Default is false: only the exact value "true" turns it on.
func (s *BotIdentityService) MuseAnimateEnabled(ctx context.Context) bool {
	if s == nil || s.settingsRepo == nil {
		return false
	}
	val, err := s.settingsRepo.Get(ctx, settingsmodel.SettingMuseAnimateAvatar)
	if err != nil {
		return false
	}
	return val == "true"
}

// LoadMuseIdentity returns Muse's stored identity and combined cache-bust version.
func (s *BotIdentityService) LoadMuseIdentity() (*chatrepo.BotIdentity, int64) {
	var id *chatrepo.BotIdentity
	if s != nil && s.msgRepo != nil {
		if loaded, err := s.msgRepo.GetBotIdentity(waTypes.MuseJID.String()); err == nil && loaded != nil {
			id = loaded
		}
	}
	if id == nil {
		id = &chatrepo.BotIdentity{BotJID: waTypes.MuseJID.String()}
	}
	s.mu.RLock()
	epoch := s.settingEpoch
	s.mu.RUnlock()
	version := id.Version + epoch
	if version <= 0 {
		version = 1
	}
	return id, version
}

// ResolveMuseEffective returns Muse's effective display name, local avatar URL
// (empty when clients should draw a neutral glyph), and version.
func (s *BotIdentityService) ResolveMuseEffective(ctx context.Context, savedContactName string) (name, avatar string, version int64) {
	customEnabled := s.MuseCustomEnabled(ctx)
	animateEnabled := customEnabled && s.MuseAnimateEnabled(ctx)
	id, ver := s.LoadMuseIdentity()
	return resolveMuseFromIdentity(id, customEnabled, animateEnabled, savedContactName, ver)
}

func resolveMuseFromIdentity(id *chatrepo.BotIdentity, customEnabled, animateEnabled bool, savedContactName string, version int64) (name, avatar string, outVer int64) {
	if saved := strings.TrimSpace(savedContactName); saved != "" {
		name = saved
	} else if customEnabled {
		if id != nil && strings.TrimSpace(id.CustomName) != "" {
			name = strings.TrimSpace(id.CustomName)
		} else if id != nil && strings.TrimSpace(id.DefaultName) != "" {
			name = strings.TrimSpace(id.DefaultName)
		} else {
			name = "Muse"
		}
	} else {
		name = "Muse"
	}

	rawAvatar := ""
	if customEnabled && id != nil {
		if animateEnabled && strings.TrimSpace(id.CustomAvatarAnimated) != "" {
			rawAvatar = strings.TrimSpace(id.CustomAvatarAnimated)
		} else if strings.TrimSpace(id.CustomAvatar) != "" {
			rawAvatar = strings.TrimSpace(id.CustomAvatar)
		}
	}
	if rawAvatar == "" && id != nil && strings.TrimSpace(id.DefaultAvatar) != "" {
		rawAvatar = strings.TrimSpace(id.DefaultAvatar)
	}
	if rawAvatar != "" {
		avatar = appendVersionParam(rawAvatar, version)
	}
	return name, avatar, version
}

// ResolveBotName returns the display name for jid when jid is Muse or Meta AI,
// preserving user-saved contact names as highest priority.
func (s *BotIdentityService) ResolveBotName(ctx context.Context, jid, savedContactName string) string {
	switch chatmodel.BotKind(jid) {
	case chatmodel.BotMuse:
		name, _, _ := s.ResolveMuseEffective(ctx, savedContactName)
		return name
	case chatmodel.BotMetaAI:
		if saved := strings.TrimSpace(savedContactName); saved != "" {
			return saved
		}
		return "Meta AI"
	default:
		return ""
	}
}

// ResolveBotNameWithContact reads any user-saved address-book name from the
// WhatsApp contact store before resolving the bot's display name.
func (s *BotIdentityService) ResolveBotNameWithContact(ctx context.Context, jid string) string {
	if chatmodel.BotDisplayName(jid) == "" {
		return ""
	}
	saved := s.savedContactName(ctx, jid)
	return s.ResolveBotName(ctx, jid, saved)
}

func (s *BotIdentityService) savedContactName(ctx context.Context, jid string) string {
	if s == nil || s.client == nil || s.client.CoreClient() == nil || s.client.CoreClient().Store == nil || s.client.CoreClient().Store.Contacts == nil {
		return ""
	}
	parsed, err := waTypes.ParseJID(jid)
	if err != nil {
		return ""
	}
	info, err := s.client.CoreClient().Store.Contacts.GetContact(ctx, parsed)
	if err != nil || !info.Found {
		return ""
	}
	return firstNonEmpty(info.FullName, info.FirstName)
}

// BotAvatarPath serves Muse's avatar directly from the active identity and
// setting so AvatarProxy never falls back to WhatsApp's empty profile query or
// returns stale cached entries.
func (s *BotIdentityService) BotAvatarPath(ctx context.Context, jid string) (localURL string, handled bool) {
	if chatmodel.BotKind(jid) != chatmodel.BotMuse {
		return "", false
	}
	_, avatar, _ := s.ResolveMuseEffective(ctx, "")
	return avatar, true
}

// ApplyChatAvatars replaces Muse's avatar field on chat rows with the resolved
// local avatar URL (or empty string when no photo is available).
func (s *BotIdentityService) ApplyChatAvatars(ctx context.Context, chats []chatrepo.Chat) {
	if s == nil || len(chats) == 0 {
		return
	}
	customEnabled := s.MuseCustomEnabled(ctx)
	animateEnabled := customEnabled && s.MuseAnimateEnabled(ctx)
	id, ver := s.LoadMuseIdentity()
	_, museAvatar, _ := resolveMuseFromIdentity(id, customEnabled, animateEnabled, "", ver)
	for i := range chats {
		if chats[i].Bot == chatmodel.BotMuse {
			chats[i].Avatar = museAvatar
		}
	}
}

// HasMuseChat reports whether the active account currently has a Muse chat row.
func (s *BotIdentityService) HasMuseChat() bool {
	if s == nil || s.msgRepo == nil {
		return false
	}
	return s.msgRepo.HasChat(waTypes.MuseJID.String())
}

// ListBots returns shortcut metadata for Muse and Meta AI so clients never
// need to hardcode bot JIDs or number patterns.
func (s *BotIdentityService) ListBots(ctx context.Context) []chatmodel.BotShortcut {
	museJID := waTypes.MuseJID.String()
	museSaved := s.savedContactName(ctx, museJID)
	museName, museAvatar, museVer := s.ResolveMuseEffective(ctx, museSaved)
	hasMuse := s.HasMuseChat()

	metaJID := waTypes.NewMetaAIJID.String()
	hasMeta := false
	if s != nil && s.msgRepo != nil {
		if s.msgRepo.HasChat(waTypes.NewMetaAIJID.String()) {
			metaJID = waTypes.NewMetaAIJID.String()
			hasMeta = true
		} else if s.msgRepo.HasChat(waTypes.MetaAIJID.String()) {
			metaJID = waTypes.MetaAIJID.String()
			hasMeta = true
		}
	}
	metaName := s.ResolveBotName(ctx, metaJID, s.savedContactName(ctx, metaJID))
	metaAvatar := "/api/avatar/" + url.PathEscape(metaJID)

	return []chatmodel.BotShortcut{
		{
			JID:     museJID,
			Kind:    chatmodel.BotMuse,
			Name:    museName,
			Avatar:  museAvatar,
			HasChat: hasMuse,
			Version: museVer,
		},
		{
			JID:     metaJID,
			Kind:    chatmodel.BotMetaAI,
			Name:    metaName,
			Avatar:  metaAvatar,
			HasChat: hasMeta,
		},
	}
}

func appendVersionParam(raw string, version int64) string {
	if raw == "" || version <= 0 {
		return raw
	}
	if strings.Contains(raw, "?") {
		return fmt.Sprintf("%s&v=%d", raw, version)
	}
	return fmt.Sprintf("%s?v=%d", raw, version)
}
