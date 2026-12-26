package service

import (
	"context"
	"regexp"
	"strings"

	waTypes "go.mau.fi/whatsmeow/types"

	chatrepo "wa-bot/internal/modules/chat/repository"
)

func (s *NameService) OwnMentionJIDs() []string {
	if s.client == nil || s.client.CoreClient() == nil || s.client.CoreClient().Store == nil {
		return nil
	}
	device := s.client.CoreClient().Store
	var ids []string
	if device.ID != nil {
		ids = append(ids, device.ID.ToNonAD().String())
	}
	if !device.LID.IsEmpty() {
		ids = append(ids, device.LID.ToNonAD().String())
	}
	return ids
}

func (s *NameService) ResolveMentionJID(jid string) string {
	if s.msgRepo != nil {
		jid = s.msgRepo.ResolveChatID(jid)
	}
	if s.client == nil || s.client.CoreClient() == nil || s.client.CoreClient().Store == nil {
		return jid
	}
	client := s.client.CoreClient()
	parsed, err := waTypes.ParseJID(jid)
	if err == nil && parsed.Server == "lid" && client.Store.LIDs != nil {
		if phone, err := client.Store.LIDs.GetPNForLID(context.Background(), parsed); err == nil && !phone.IsEmpty() {
			if s.msgRepo != nil {
				_ = s.msgRepo.SaveLIDMapping(parsed.ToNonAD().String(), phone.ToNonAD().String())
			}
			return phone.ToNonAD().String()
		}
	}
	return jid
}

func (s *NameService) EnrichMessageMentions(msg *chatrepo.Message, ownJIDs []string) {
	if msg.Extra == nil || len(msg.Extra.Mentions) == 0 {
		return
	}
	s.EnrichMessageMentionsWithResolver(msg, ownJIDs, s.Resolver(false))
}

func (s *NameService) EnrichMessageMentionsWithResolver(msg *chatrepo.Message, ownJIDs []string, resolver *NameResolver) {
	if msg.Extra == nil || len(msg.Extra.Mentions) == 0 {
		return
	}
	extra := msg.Extra
	extra.MentionsMe = false
	if extra.MentionNames == nil {
		extra.MentionNames = make(map[string]string)
	}
	extra.MentionChats = make(map[string]string)
	resolveJID := func(jid string) string {
		if resolver.lids != nil {
			if mapped, ok := resolver.lids[jid]; ok && mapped != "" {
				return mapped
			}
			if !strings.HasSuffix(jid, "@lid") {
				return jid
			}
			resolved := s.ResolveMentionJID(jid)
			resolver.lids[jid] = resolved
			return resolved
		}
		return s.ResolveMentionJID(jid)
	}
	own := make(map[string]bool, len(ownJIDs))
	for _, jid := range ownJIDs {
		own[resolveJID(jid)] = true
	}
	for _, mentioned := range extra.Mentions {
		jid := resolveJID(mentioned)
		extra.MentionChats[mentioned] = jid
		isOwn := own[jid]
		if isOwn && msg.Status == "received" && !msg.IsAutomatic {
			extra.MentionsMe = true
		}
		name := ""
		if s.msgRepo != nil {
			name, _ = s.msgRepo.GetContactName(jid)
		}
		if strings.TrimSpace(name) == "" {
			if parsed, err := waTypes.ParseJID(jid); err == nil {
				var contact waTypes.ContactInfo
				var ok bool
				if resolver.contacts != nil {
					contact, ok = resolver.contacts[parsed]
				} else if s.client != nil && s.client.CoreClient() != nil && s.client.CoreClient().Store != nil && s.client.CoreClient().Store.Contacts != nil {
					if fetched, err := s.client.CoreClient().Store.Contacts.GetContact(context.Background(), parsed); err == nil && fetched.Found {
						contact = fetched
						ok = true
					}
				}
				if ok && contact.Found {
					for _, candidate := range []string{contact.FullName, contact.PushName, contact.FirstName, contact.BusinessName} {
						if strings.TrimSpace(candidate) != "" {
							name = candidate
							break
						}
					}
				}
			}
		}
		if strings.TrimSpace(name) == "" && s.groupRepo != nil {
			if group, err := s.groupRepo.GetGroupCache(msg.ChatID); err == nil {
				for _, member := range group.Participants {
					if resolveJID(member.JID) == jid && strings.TrimSpace(member.Name) != "" {
						name = member.Name
						break
					}
				}
			}
		}
		if strings.TrimSpace(name) == "" && isOwn {
			name = "You"
		}
		if strings.TrimSpace(name) == "" && strings.HasSuffix(jid, "@s.whatsapp.net") {
			phone := strings.SplitN(jid, "@", 2)[0]
			if phone != "" && strings.Trim(phone, "0123456789") == "" {
				name = "+" + phone
			}
		}
		if !isOwn {
			name = resolver.Resolve(jid, name)
		}
		if name = strings.TrimSpace(name); name != "" {
			extra.MentionNames[mentioned] = name
		}
	}
}

func (s *NameService) EnrichMessagesMentions(messages []chatrepo.Message) {
	if len(messages) == 0 {
		return
	}
	resolver := s.NewResolver()
	for i := range messages {
		if messages[i].From == "me" || messages[i].From == "" {
			continue
		}
		if name := resolver.Resolve(messages[i].From, messages[i].SenderName); name != "" {
			messages[i].SenderName = name
		}
	}
	own := s.OwnMentionJIDs()
	for i := range messages {
		s.EnrichMessageMentionsWithResolver(&messages[i], own, resolver)
	}
}

var mentionToken = regexp.MustCompile(`@(\d+)`)

// ApplyMentionNames replaces "@<number>" in content by "@<name>" for mentions with resolved names.
func ApplyMentionNames(content string, extra *chatrepo.MessageExtra) string {
	if extra == nil || len(extra.MentionNames) == 0 {
		return content
	}
	names := make(map[string]string, len(extra.MentionNames))
	for jid, name := range extra.MentionNames {
		if name = strings.TrimSpace(name); name != "" {
			names[strings.SplitN(jid, "@", 2)[0]] = name
		}
	}
	return mentionToken.ReplaceAllStringFunc(content, func(token string) string {
		if name, ok := names[token[1:]]; ok {
			return "@" + name
		}
		return token
	})
}

// ApplyChatPreviewMentions shows people's names instead of numbers in the last-message preview.
func (s *NameService) ApplyChatPreviewMentions(chats []chatrepo.Chat, resolver *NameResolver) {
	var ids []string
	for i := range chats {
		if chats[i].LastMessageID != "" && mentionToken.MatchString(chats[i].LastMsg) {
			ids = append(ids, chats[i].LastMessageID)
		}
	}
	if len(ids) == 0 || s.msgRepo == nil {
		return
	}
	messages, err := s.msgRepo.PreviewMessages(ids)
	if err != nil {
		return
	}
	own := s.OwnMentionJIDs()
	for i := range chats {
		msg := messages[chats[i].LastMessageID]
		if msg == nil || msg.Content != chats[i].LastMsg {
			continue
		}
		s.EnrichMessageMentionsWithResolver(msg, own, resolver)
		chats[i].LastMsg = ApplyMentionNames(chats[i].LastMsg, msg.Extra)
	}
}
