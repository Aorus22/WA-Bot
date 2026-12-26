package whatsapp

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/util/random"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	waTypes "go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	groupmodel "wa-bot/internal/modules/group/model"
)

// CommunityLookup lets the client ask how a group relates to a community. The
// logger that stores messages implements it from the cached groups.
type CommunityLookup interface {
	GroupKind(jid string) groupmodel.GroupKind
}

func (w *WhatsAppClient) groupKind(jid waTypes.JID) groupmodel.GroupKind {
	if jid.Server != waTypes.GroupServer {
		return groupmodel.GroupKind{}
	}
	if lookup, ok := w.logger.(CommunityLookup); ok {
		return lookup.GroupKind(jid.ToNonAD().String())
	}
	return groupmodel.GroupKind{}
}

// postTarget redirects a message for a community to its announcement group,
// because the community itself holds no messages.
func (w *WhatsAppClient) postTarget(to waTypes.JID) waTypes.JID {
	kind := w.groupKind(to)
	if !kind.IsCommunity || kind.AnnouncementJID == "" {
		return to
	}
	if jid, err := waTypes.ParseJID(kind.AnnouncementJID); err == nil && !jid.IsEmpty() {
		return jid
	}
	return to
}

// OwnJIDs returns the account's phone-number and LID identities.
func (w *WhatsAppClient) OwnJIDs() []waTypes.JID {
	if w == nil || w.client == nil || w.client.Store == nil {
		return nil
	}
	var ids []waTypes.JID
	if id := w.client.Store.ID; id != nil {
		ids = append(ids, id.ToNonAD())
	}
	if lid := w.client.Store.LID; !lid.IsEmpty() {
		ids = append(ids, lid.ToNonAD())
	}
	return ids
}

func parseGroupJID(id string) (waTypes.JID, error) {
	jid, err := waTypes.ParseJID(id)
	if err != nil {
		return waTypes.EmptyJID, err
	}
	if jid.Server != waTypes.GroupServer || jid.User == "" {
		return waTypes.EmptyJID, fmt.Errorf("%q is not a group ID", id)
	}
	return jid, nil
}

// CreateCommunity creates a community. WhatsApp adds its announcement group.
func (w *WhatsAppClient) CreateCommunity(ctx context.Context, name string) (*waTypes.GroupInfo, error) {
	return w.client.CreateGroup(ctx, whatsmeow.ReqCreateGroup{
		Name:        name,
		GroupParent: waTypes.GroupParent{IsParent: true},
	})
}

// CreateCommunityGroup creates a group that is linked to a community.
func (w *WhatsAppClient) CreateCommunityGroup(ctx context.Context, communityID, name string, participants []string) (*waTypes.GroupInfo, error) {
	community, err := parseGroupJID(communityID)
	if err != nil {
		return nil, err
	}
	return w.client.CreateGroup(ctx, whatsmeow.ReqCreateGroup{
		Name:              name,
		Participants:      parseJIDs(participants),
		GroupLinkedParent: waTypes.GroupLinkedParent{LinkedParentJID: community},
	})
}

// LinkCommunityGroup adds an existing group to a community.
func (w *WhatsAppClient) LinkCommunityGroup(ctx context.Context, communityID, groupID string) error {
	community, group, err := parseCommunityPair(communityID, groupID)
	if err != nil {
		return err
	}
	return w.client.LinkGroup(ctx, community, group)
}

// UnlinkCommunityGroup removes a group from a community; the group remains.
func (w *WhatsAppClient) UnlinkCommunityGroup(ctx context.Context, communityID, groupID string) error {
	community, group, err := parseCommunityPair(communityID, groupID)
	if err != nil {
		return err
	}
	return w.client.UnlinkGroup(ctx, community, group)
}

func parseCommunityPair(communityID, groupID string) (community, group waTypes.JID, err error) {
	if community, err = parseGroupJID(communityID); err != nil {
		return
	}
	group, err = parseGroupJID(groupID)
	return
}

// GetCommunityGroups lists every group of a community, including the ones the
// account has not joined.
func (w *WhatsAppClient) GetCommunityGroups(ctx context.Context, communityID string) ([]*waTypes.GroupLinkTarget, error) {
	community, err := parseGroupJID(communityID)
	if err != nil {
		return nil, err
	}
	return w.client.GetSubGroups(ctx, community)
}

// AnnouncementGroup returns the announcement group of a community, asking
// WhatsApp when it is not cached yet.
func (w *WhatsAppClient) AnnouncementGroup(ctx context.Context, communityID string) (string, error) {
	community, err := parseGroupJID(communityID)
	if err != nil {
		return "", err
	}
	kind := w.groupKind(community)
	if kind.IsAnnouncement {
		return communityID, nil
	}
	if kind.IsCommunity && kind.AnnouncementJID != "" {
		return kind.AnnouncementJID, nil
	}
	groups, err := w.client.GetSubGroups(ctx, community)
	if err != nil {
		return "", err
	}
	for _, group := range groups {
		if group.IsDefaultSubGroup {
			return group.JID.String(), nil
		}
	}
	return "", fmt.Errorf("%s has no announcement group; is it a community?", communityID)
}

// GetCommunityParticipants lists the members of all groups of a community.
func (w *WhatsAppClient) GetCommunityParticipants(ctx context.Context, communityID string) ([]waTypes.JID, error) {
	community, err := parseGroupJID(communityID)
	if err != nil {
		return nil, err
	}
	return w.client.GetLinkedGroupsParticipants(ctx, community)
}

// GetJoinedGroupCaches fetches every group the account is in as snapshots.
func (w *WhatsAppClient) GetJoinedGroupCaches(ctx context.Context) ([]*groupmodel.GroupCache, error) {
	groups, err := w.client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, err
	}
	own := w.OwnJIDs()
	caches := make([]*groupmodel.GroupCache, 0, len(groups))
	for _, info := range groups {
		cache := BuildGroupCache(info, own...)
		if cache.OwnRole == "" {
			// Being in the list means being a member.
			cache.OwnRole = "member"
		}
		caches = append(caches, cache)
	}
	return caches, nil
}

// rootInfo describes the announcement a reaction or comment belongs to.
// author is empty or "me" for the account's own messages.
func (w *WhatsAppClient) RootInfo(chat waTypes.JID, msgID, author string) (*waTypes.MessageInfo, error) {
	return w.rootInfo(chat, msgID, author)
}

func (w *WhatsAppClient) rootInfo(chat waTypes.JID, msgID, author string) (*waTypes.MessageInfo, error) {
	info := &waTypes.MessageInfo{ID: msgID}
	info.Chat = chat
	info.IsGroup = true
	if author != "" && author != "me" {
		jid, err := waTypes.ParseJID(author)
		if err != nil {
			return nil, err
		}
		info.Sender = jid.ToNonAD()
	}
	own := w.OwnJIDs()
	if info.Sender.IsEmpty() {
		if len(own) == 0 {
			return nil, whatsmeow.ErrNotLoggedIn
		}
		info.Sender = own[0]
	}
	for _, id := range own {
		if info.Sender.User == id.User && info.Sender.Server == id.Server {
			info.IsFromMe = true
		}
	}
	return info, nil
}

// stampSecret gives a post the secret that reactions and comments in an
// announcement group are encrypted with. Without it nobody could answer it.
func stampSecret(msg *waProto.Message) {
	if msg == nil || msg.ReactionMessage != nil || msg.EncReactionMessage != nil || msg.PollUpdateMessage != nil ||
		msg.ProtocolMessage != nil || msg.EditedMessage != nil || msg.PinInChatMessage != nil {
		return
	}
	if msg.MessageContextInfo == nil {
		msg.MessageContextInfo = &waProto.MessageContextInfo{}
	}
	if len(msg.MessageContextInfo.MessageSecret) == 0 {
		msg.MessageContextInfo.MessageSecret = random.Bytes(32)
	}
}

func announcementSecretError(err error) error {
	if errors.Is(err, whatsmeow.ErrOriginalMessageSecretNotFound) {
		return fmt.Errorf("this announcement arrived before the account was linked here, so it cannot be answered from this device: %w", err)
	}
	return err
}

// sendAnnouncementReaction reacts in an announcement group, where reactions
// are encrypted with the secret of the message they belong to.
func (w *WhatsAppClient) sendAnnouncementReaction(ctx context.Context, chat waTypes.JID, msgID, emoji, author string) error {
	msg, err := w.buildAnnouncementReaction(ctx, chat, msgID, emoji, author)
	if err != nil {
		return err
	}
	// Meta makes whatsmeow send under the LID, which the encryption is bound to.
	_, err = w.sendMessage(ctx, chat, msg, whatsmeow.SendRequestExtra{Meta: &waTypes.MsgMetaInfo{}})
	return err
}

func (w *WhatsAppClient) BuildAnnouncementReaction(ctx context.Context, chat waTypes.JID, msgID, emoji, author string) (*waProto.Message, error) {
	return w.buildAnnouncementReaction(ctx, chat, msgID, emoji, author)
}

func (w *WhatsAppClient) buildAnnouncementReaction(ctx context.Context, chat waTypes.JID, msgID, emoji, author string) (*waProto.Message, error) {
	root, err := w.rootInfo(chat, msgID, author)
	if err != nil {
		return nil, err
	}
	reaction := w.client.BuildReaction(chat, root.Sender, msgID, emoji).GetReactionMessage()
	enc, err := w.client.EncryptReaction(ctx, root, reaction)
	if err != nil {
		return nil, announcementSecretError(err)
	}
	return &waProto.Message{EncReactionMessage: enc}, nil
}

// SendComment answers a post in a community's announcement group. Members can
// comment there even though only admins can post.
func (w *WhatsAppClient) SendComment(ctx context.Context, to, msgID, author, text string, mentions []string, isAutomatic bool) (string, error) {
	target, err := parseGroupJID(to)
	if err != nil {
		return "", err
	}
	target = w.postTarget(target)
	root, err := w.rootInfo(target, msgID, author)
	if err != nil {
		return "", err
	}
	mentions = normalizeMentionJIDs(mentions)
	comment := &waProto.Message{Conversation: proto.String(text)}
	if len(mentions) > 0 {
		comment = &waProto.Message{ExtendedTextMessage: &waProto.ExtendedTextMessage{
			Text:        proto.String(text),
			ContextInfo: &waProto.ContextInfo{MentionedJID: mentions},
		}}
	}
	enc, err := w.client.EncryptComment(ctx, root, comment)
	if err != nil {
		return "", announcementSecretError(err)
	}
	resp, err := w.sendMessage(ctx, target, enc, whatsmeow.SendRequestExtra{Meta: &waTypes.MsgMetaInfo{
		ThreadMessageID:        msgID,
		ThreadMessageSenderJID: root.Sender,
	}})
	if err != nil {
		return "", err
	}
	w.logWithMentions(resp.ID, target.String(), text, "text", "", isAutomatic, msgID, mentions)
	return resp.ID, nil
}

// SetReplyContext marks msg as an answer to another message. A decrypted
// comment carries its target outside the message, so it is put back here for
// the code that stores replies.
func SetReplyContext(msg *waProto.Message, msgID, participant string) {
	if msg == nil || msgID == "" {
		return
	}
	if text := msg.GetConversation(); text != "" {
		msg.ExtendedTextMessage = &waProto.ExtendedTextMessage{Text: proto.String(text)}
		msg.Conversation = nil
	}
	ci := getContextInfoForForward(msg)
	if ci == nil {
		return
	}
	ci.StanzaID = proto.String(msgID)
	if participant != "" {
		ci.Participant = proto.String(participant)
	}
}

func StampSecret(msg *waProto.Message) { stampSecret(msg) }
