package service

import (
	"context"
	"strings"

	waTypes "go.mau.fi/whatsmeow/types"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodel "wa-bot/internal/modules/group/model"
	grouprepo "wa-bot/internal/modules/group/repository"
	settingsmodel "wa-bot/internal/modules/settings/model"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	"wa-bot/internal/platform/whatsapp"
)

// NameService resolves display names and mention annotations across chats,
// messages, contacts, groups, and call logs.
type NameService struct {
	client       *whatsapp.WhatsAppClient
	msgRepo      *chatrepo.MessageStore
	groupRepo    *grouprepo.Store
	settingsRepo settingsrepo.Repository
	botIdentity  *BotIdentityService
}

func NewNameService(
	client *whatsapp.WhatsAppClient,
	msgRepo *chatrepo.MessageStore,
	groupRepo *grouprepo.Store,
	settingsRepo settingsrepo.Repository,
) *NameService {
	return &NameService{
		client:       client,
		msgRepo:      msgRepo,
		groupRepo:    groupRepo,
		settingsRepo: settingsRepo,
	}
}

// SetBotIdentityService configures dynamic Muse identity & setting resolution.
func (s *NameService) SetBotIdentityService(svc *BotIdentityService) {
	s.botIdentity = svc
}

// NameResolver turns a JID into the name to display under the current mode.
// Create one per request: in bulk mode it preloads contacts and LID mappings once.
type NameResolver struct {
	svc             *NameService
	mode            string
	museCustom      bool
	museAnimate     bool
	museIdentity    *chatrepo.BotIdentity
	museIdentityVer int64
	own             map[string]bool
	cache           map[string]string
	contacts        map[waTypes.JID]waTypes.ContactInfo
	lids            map[string]string
}

func (s *NameService) NewResolver() *NameResolver {
	return s.Resolver(true)
}

func (s *NameService) Resolver(bulk bool) *NameResolver {
	mode := settingsmodel.NameModeProfile
	if s.settingsRepo != nil {
		if value, err := s.settingsRepo.Get(context.Background(), settingsmodel.SettingContactNameMode); err == nil && value == settingsmodel.NameModeSaved {
			mode = settingsmodel.NameModeSaved
		}
	}
	museCustom := false
	museAnimate := false
	var museIdentity *chatrepo.BotIdentity
	var museVer int64 = 1
	if s.botIdentity != nil {
		museCustom = s.botIdentity.MuseCustomEnabled(context.Background())
		museAnimate = museCustom && s.botIdentity.MuseAnimateEnabled(context.Background())
		museIdentity, museVer = s.botIdentity.LoadMuseIdentity()
	} else if s.settingsRepo != nil {
		if value, err := s.settingsRepo.Get(context.Background(), settingsmodel.SettingMuseCustomIdentity); err == nil && value == "true" {
			museCustom = true
			if anim, err := s.settingsRepo.Get(context.Background(), settingsmodel.SettingMuseAnimateAvatar); err == nil && anim == "true" {
				museAnimate = true
			}
		}
	}
	own := make(map[string]bool)
	for _, jid := range s.OwnMentionJIDs() {
		own[jid] = true
	}
	var contacts map[waTypes.JID]waTypes.ContactInfo
	if bulk && s.client != nil && s.client.CoreClient() != nil && s.client.CoreClient().Store != nil && s.client.CoreClient().Store.Contacts != nil {
		if all, err := s.client.CoreClient().Store.Contacts.GetAllContacts(context.Background()); err == nil {
			contacts = all
		}
	}
	var lids map[string]string
	if bulk && s.msgRepo != nil {
		if all, err := s.msgRepo.GetAllLIDMappings(); err == nil {
			lids = all
		}
	}
	return &NameResolver{
		svc:             s,
		mode:            mode,
		museCustom:      museCustom,
		museAnimate:     museAnimate,
		museIdentity:    museIdentity,
		museIdentityVer: museVer,
		own:             own,
		cache:           make(map[string]string),
		contacts:        contacts,
		lids:            lids,
	}
}

// Resolve returns the display name for jid. stored is used when nothing better is known.
func (r *NameResolver) Resolve(jid, stored string) string {
	stored = strings.TrimSpace(stored)
	if botName := chatmodel.BotDisplayName(jid); botName != "" {
		saved := r.savedContactName(jid)
		if chatmodel.BotKind(jid) == chatmodel.BotMuse {
			name, _, _ := resolveMuseFromIdentity(r.museIdentity, r.museCustom, false, saved, r.museIdentityVer)
			return name
		}
		if saved != "" {
			return saved
		}
		return botName
	}
	if !strings.HasSuffix(jid, "@s.whatsapp.net") && !strings.HasSuffix(jid, "@lid") {
		return stored
	}
	if r.own[jid] {
		return stored
	}
	key := jid + "\x00" + stored
	if name, ok := r.cache[key]; ok {
		return name
	}
	name := r.compute(jid, stored)
	r.cache[key] = name
	return name
}

// savedContactName returns only a user-saved address-book name (FullName/FirstName),
// ignoring push names and business names.
func (r *NameResolver) savedContactName(candidate string) string {
	parsed, err := waTypes.ParseJID(candidate)
	if err != nil {
		return ""
	}
	var info waTypes.ContactInfo
	var ok bool
	if r.contacts != nil {
		info, ok = r.contacts[parsed]
	} else if r.svc != nil && r.svc.client != nil && r.svc.client.CoreClient() != nil && r.svc.client.CoreClient().Store != nil && r.svc.client.CoreClient().Store.Contacts != nil {
		if fetched, err := r.svc.client.CoreClient().Store.Contacts.GetContact(context.Background(), parsed); err == nil && fetched.Found {
			info = fetched
			ok = true
		}
	}
	if !ok || !info.Found {
		return ""
	}
	return firstNonEmpty(info.FullName, info.FirstName)
}

func (r *NameResolver) compute(jid, stored string) string {
	phoneJID := jid
	if r.lids != nil {
		if mapped, ok := r.lids[jid]; ok && mapped != "" {
			phoneJID = mapped
		} else if strings.HasSuffix(jid, "@lid") {
			phoneJID = r.svc.ResolveMentionJID(jid)
			r.lids[jid] = phoneJID
		}
	} else {
		phoneJID = r.svc.ResolveMentionJID(jid)
	}
	if r.own[phoneJID] {
		return stored
	}
	var saved, push, business string
	lookup := func(candidate string) {
		parsed, err := waTypes.ParseJID(candidate)
		if err != nil {
			return
		}
		var info waTypes.ContactInfo
		var ok bool
		if r.contacts != nil {
			info, ok = r.contacts[parsed]
		} else if r.svc.client != nil && r.svc.client.CoreClient() != nil && r.svc.client.CoreClient().Store != nil && r.svc.client.CoreClient().Store.Contacts != nil {
			if fetched, err := r.svc.client.CoreClient().Store.Contacts.GetContact(context.Background(), parsed); err == nil && fetched.Found {
				info = fetched
				ok = true
			}
		}
		if !ok || !info.Found {
			return
		}
		if saved == "" {
			saved = firstNonEmpty(info.FullName, info.FirstName)
		}
		if push == "" {
			push = strings.TrimSpace(info.PushName)
		}
		if business == "" {
			business = strings.TrimSpace(info.BusinessName)
		}
	}
	lookup(phoneJID)
	if jid != phoneJID {
		lookup(jid)
	}
	number := ""
	if strings.HasSuffix(phoneJID, "@s.whatsapp.net") {
		if user := strings.SplitN(phoneJID, "@", 2)[0]; user != "" && strings.Trim(user, "0123456789") == "" {
			number = "+" + user
		}
	}
	if stored == "" || strings.Contains(stored, "@") || strings.TrimLeft(stored, "+0123456789") == "" {
		stored = ""
	}

	if r.mode == settingsmodel.NameModeSaved {
		return firstNonEmpty(saved, business, number, push, stored)
	}
	return firstNonEmpty(push, stored, saved, business, number)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func (s *NameService) ApplyChatNames(chats []chatrepo.Chat) {
	s.NewResolver().ApplyChatNames(chats)
}

func (r *NameResolver) ApplyChatNames(chats []chatrepo.Chat) {
	_, museAvatar, _ := resolveMuseFromIdentity(r.museIdentity, r.museCustom, r.museAnimate, "", r.museIdentityVer)
	for i := range chats {
		if !chats[i].IsGroup {
			if name := r.Resolve(chats[i].ID, chats[i].Name); name != "" {
				chats[i].Name = name
			}
			if chats[i].Bot == chatmodel.BotMuse {
				chats[i].Avatar = museAvatar
			}
		}
	}
}

func (s *NameService) ApplyContactNames(contacts []chatrepo.Contact) {
	resolver := s.NewResolver()
	for i := range contacts {
		if name := resolver.Resolve(contacts[i].JID, contacts[i].Name); name != "" {
			contacts[i].Name = name
		}
	}
}

func (s *NameService) ApplySenderNames(messages []chatrepo.Message) {
	resolver := s.NewResolver()
	for i := range messages {
		if messages[i].From == "me" || messages[i].From == "" {
			continue
		}
		if name := resolver.Resolve(messages[i].From, messages[i].SenderName); name != "" {
			messages[i].SenderName = name
		}
	}
}

// ApplyGroupDisplayNames applies display names to a group cache snapshot for API output.
func (s *NameService) ApplyGroupDisplayNames(cache *groupmodel.GroupCache) {
	if cache == nil {
		return
	}
	resolver := s.NewResolver()
	for i := range cache.Participants {
		p := &cache.Participants[i]
		if p.Name == "You" {
			continue
		}
		if name := resolver.Resolve(p.JID, p.Name); name != "" {
			p.Name = name
		}
	}
}

// ResolvePeerName resolves a single contact JID's display name (used by call logs).
func (s *NameService) ResolvePeerName(target string) (id, name string) {
	id = target
	if parsed, err := waTypes.ParseJID(target); err == nil && !parsed.IsEmpty() {
		id = parsed.ToNonAD().String()
	}
	id = s.ResolveMentionJID(id)
	stored := ""
	if s.msgRepo != nil {
		stored, _ = s.msgRepo.GetContactName(id)
	}
	return id, s.NewResolver().Resolve(id, stored)
}
