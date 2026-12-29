package handler

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"go.mau.fi/whatsmeow"
	waTypes "go.mau.fi/whatsmeow/types"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodel "wa-bot/internal/modules/group/model"
	grouprepo "wa-bot/internal/modules/group/repository"
	"wa-bot/internal/platform/httpx"
	whatsappInfra "wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

// GroupHandler exposes full group management over REST. Every mutating
// endpoint refreshes the cached group snapshot afterwards so clients get the
// authoritative state back.
type DisplayNameService interface {
	ApplyGroupDisplayNames(cache *groupmodel.GroupCache)
}

type GroupHandler struct {
	groups      *grouprepo.Store
	chatStore   *chatrepo.MessageStore
	client      *whatsappInfra.WhatsAppClient
	broadcaster ws.Broadcaster
	names       DisplayNameService
}

func NewGroupHandler(
	groups *grouprepo.Store,
	chatStore *chatrepo.MessageStore,
	client *whatsappInfra.WhatsAppClient,
	broadcaster ws.Broadcaster,
	names DisplayNameService,
) *GroupHandler {
	return &GroupHandler{
		groups:      groups,
		chatStore:   chatStore,
		client:      client,
		broadcaster: broadcaster,
		names:       names,
	}
}

func (gh *GroupHandler) GroupCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 30*time.Second)
}

func (gh *GroupHandler) groupCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return gh.GroupCtx(r)
}

// GetGroup returns the cached group snapshot, refreshing it from the server
// when there is no cache yet.
func (gh *GroupHandler) GetGroup(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	if gh.groups == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}

	cache, err := gh.groups.GetGroupCache(groupID)
	if err != nil {
		ctx, cancel := gh.groupCtx(r)
		defer cancel()
		info, ferr := gh.client.FetchGroupInfo(ctx, groupID)
		if ferr != nil {
			httpx.WriteError(w, http.StatusBadGateway, ferr.Error())
			return
		}
		cache = whatsappInfra.BuildGroupCache(info, gh.client.OwnJIDs()...)
	}
	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	gh.enrichParticipantNames(ctx, cache)
	if err := gh.groups.SaveGroupCache(cache); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Names follow the contact-name setting at read time, so the stored
	// snapshot keeps the profile names.
	gh.applyDisplayNames(cache)
	cache.MentionBots = chatmodel.InlineMentionBots()
	httpx.WriteJSON(w, cache)
}

func (gh *GroupHandler) enrichParticipantNames(ctx context.Context, group *groupmodel.GroupCache) {
	if group == nil || gh.client == nil {
		return
	}
	client := gh.client.CoreClient()
	if client == nil || client.Store == nil {
		return
	}
	ownJID := ownJIDOf(gh).ToNonAD().String()
	for i := range group.Participants {
		participant := &group.Participants[i]
		if strings.TrimSpace(participant.Name) != "" {
			continue
		}
		if participant.JID == ownJID && ownJID != "" {
			participant.Name = "You"
			continue
		}
		if gh.chatStore != nil {
			if name, err := gh.chatStore.GetContactName(participant.JID); err == nil && strings.TrimSpace(name) != "" {
				participant.Name = strings.TrimSpace(name)
				continue
			}
		}
		jid, err := waTypes.ParseJID(participant.JID)
		if err != nil || client.Store.Contacts == nil {
			continue
		}
		contact, err := client.Store.Contacts.GetContact(ctx, jid)
		if err != nil || !contact.Found {
			continue
		}
		name := strings.TrimSpace(contact.FullName)
		if name == "" {
			name = strings.TrimSpace(contact.PushName)
		}
		if name == "" {
			name = strings.TrimSpace(contact.FirstName)
		}
		if name == "" {
			name = strings.TrimSpace(contact.BusinessName)
		}
		if name == "" {
			continue
		}
		participant.Name = name
		if gh.chatStore != nil {
			_ = gh.chatStore.SaveContact(&chatrepo.Contact{
				ID:   participant.JID,
				Name: name,
				JID:  participant.JID,
			})
		}
	}
}

// applyDisplayNames renames participants as the contact-name setting asks.
func (gh *GroupHandler) applyDisplayNames(group *groupmodel.GroupCache) {
	if group == nil || gh.names == nil {
		return
	}
	gh.names.ApplyGroupDisplayNames(group)
}

func ownJIDOf(gh *GroupHandler) waTypes.JID {
	if id := gh.client.CoreClient().Store.ID; id != nil {
		return id.ToNonAD()
	}
	return waTypes.EmptyJID
}

// CreateGroup creates a group with the given name and participant JIDs.
func (gh *GroupHandler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	var req struct {
		Name         string   `json:"name"`
		Participants []string `json:"participants"`
		CommunityID  string   `json:"communityId"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name == "" || len(req.Participants) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "name and at least one participant are required")
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	var info *waTypes.GroupInfo
	var err error
	if req.CommunityID != "" {
		info, err = gh.client.CreateCommunityGroup(ctx, req.CommunityID, req.Name, req.Participants)
	} else {
		info, err = gh.client.CreateGroup(ctx, req.Name, req.Participants)
	}
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}

	cache := gh.SaveNewGroup(info, req.CommunityID)
	gh.broadcaster.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "group_created"})
	httpx.WriteSuccess(w, map[string]interface{}{"group": cache})
}

// saveNewGroup caches a group this account just created and gives it a chat.
func (gh *GroupHandler) SaveNewGroup(info *waTypes.GroupInfo, communityID string) *groupmodel.GroupCache {
	cache := whatsappInfra.BuildGroupCache(info, gh.client.OwnJIDs()...)
	if cache.OwnRole == "" {
		cache.OwnRole = "superadmin"
	}
	if communityID != "" {
		cache.CommunityJID = communityID
	}
	if repo := gh.groups; repo != nil {
		_ = repo.SaveGroupCache(cache)
		if !cache.IsCommunity {
			_ = repo.EnsureGroupChat(cache.JID, cache.Name)
		}
	}
	return cache
}

// UpdateGroup applies name/description/settings changes.
func (gh *GroupHandler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	groupID := mux.Vars(r)["id"]
	var req struct {
		Name          *string `json:"name"`
		Description   *string `json:"description"`
		Locked        *bool   `json:"locked"`
		Announce      *bool   `json:"announce"`
		JoinApproval  *bool   `json:"joinApproval"`
		MemberAddMode *string `json:"memberAddMode"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	if req.Name != nil && *req.Name != "" {
		if err := gh.client.SetGroupName(ctx, groupID, *req.Name); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if req.Description != nil {
		if err := gh.client.SetGroupDescription(ctx, groupID, *req.Description); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if req.Locked != nil {
		if err := gh.client.SetGroupLocked(ctx, groupID, *req.Locked); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if req.Announce != nil {
		if err := gh.client.SetGroupAnnounce(ctx, groupID, *req.Announce); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if req.JoinApproval != nil {
		if err := gh.client.SetGroupJoinApproval(ctx, groupID, *req.JoinApproval); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	if req.MemberAddMode != nil {
		if err := gh.client.SetGroupMemberAddMode(ctx, groupID, *req.MemberAddMode); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	}

	gh.respondWithRefreshedGroup(w, r, groupID)
}

// SetGroupPhoto uploads a new group avatar (multipart "file"; empty body
// removes the photo).
func (gh *GroupHandler) SetGroupPhoto(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	groupID := mux.Vars(r)["id"]

	var photo []byte
	if err := r.ParseMultipartForm(10 << 20); err == nil {
		if file, _, ferr := r.FormFile("file"); ferr == nil {
			defer file.Close()
			photo, _ = io.ReadAll(file)
		}
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	if _, err := gh.client.SetGroupPhoto(ctx, groupID, photo); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	gh.respondWithRefreshedGroup(w, r, groupID)
}

// UpdateParticipants adds/removes/promotes/demotes members.
func (gh *GroupHandler) UpdateParticipants(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	groupID := mux.Vars(r)["id"]
	var req struct {
		Action string   `json:"action"` // add | remove | promote | demote
		JIDs   []string `json:"jids"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	if _, err := gh.client.UpdateGroupParticipants(ctx, groupID, req.JIDs, participantAction(req.Action)); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	gh.respondWithRefreshedGroup(w, r, groupID)
}

func participantAction(action string) whatsmeow.ParticipantChange {
	switch action {
	case "add":
		return whatsmeow.ParticipantChangeAdd
	case "remove":
		return whatsmeow.ParticipantChangeRemove
	case "promote":
		return whatsmeow.ParticipantChangePromote
	case "demote":
		return whatsmeow.ParticipantChangeDemote
	default:
		return ""
	}
}

// InviteLink returns (and optionally resets) the group invite link.
func (gh *GroupHandler) InviteLink(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	reset := r.URL.Query().Get("reset") == "true" || r.Method == "POST"
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	link, err := gh.client.GetGroupInviteLink(ctx, groupID, reset)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteSuccess(w, map[string]interface{}{"link": link})
}

// PreviewLink peeks at a group via invite link without joining.
func (gh *GroupHandler) PreviewLink(w http.ResponseWriter, r *http.Request) {
	link := r.URL.Query().Get("url")
	if link == "" {
		httpx.WriteError(w, http.StatusBadRequest, "url query parameter is required")
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	info, err := gh.client.GetGroupInfoFromLink(ctx, link)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteSuccess(w, map[string]interface{}{
		"jid":              info.JID.String(),
		"name":             info.Name,
		"participantCount": info.ParticipantCount,
		"description":      info.Topic,
	})
}

// JoinLink joins a group via invite link.
func (gh *GroupHandler) JoinLink(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil || req.URL == "" {
		httpx.WriteError(w, http.StatusBadRequest, "url is required")
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	jid, err := gh.client.JoinGroupWithLink(ctx, req.URL)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	gh.broadcaster.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "joined_group"})
	httpx.WriteSuccess(w, map[string]interface{}{"jid": jid})
}

// JoinRequests lists pending join requests.
func (gh *GroupHandler) JoinRequests(w http.ResponseWriter, r *http.Request) {
	groupID := mux.Vars(r)["id"]
	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	requests, err := gh.client.GetGroupJoinRequests(ctx, groupID)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	jids := make([]waTypes.JID, len(requests))
	for i, req := range requests {
		jids[i] = req.JID
	}
	httpx.WriteJSON(w, gh.NamedMembers(ctx, jids))
}

type namedMember struct {
	JID  string `json:"jid"`
	Name string `json:"name"`
}

// namedMembers adds display names to a list of accounts.
func (gh *GroupHandler) NamedMembers(ctx context.Context, jids []waTypes.JID) []namedMember {
	group := &groupmodel.GroupCache{Participants: make([]groupmodel.GroupParticipantInfo, len(jids))}
	for i, jid := range jids {
		id := jid.ToNonAD().String()
		if gh.chatStore != nil {
			id = gh.chatStore.ResolveChatID(id)
		}
		group.Participants[i].JID = id
	}
	gh.enrichParticipantNames(ctx, group)
	gh.applyDisplayNames(group)
	members := make([]namedMember, len(jids))
	for i, p := range group.Participants {
		name := p.Name
		if name == "" {
			if user, _, _ := strings.Cut(p.JID, "@"); strings.HasSuffix(p.JID, "@s.whatsapp.net") {
				name = "+" + user
			}
		}
		// The original ID is the one WhatsApp expects back.
		members[i] = namedMember{JID: jids[i].ToNonAD().String(), Name: name}
	}
	return members
}

// UpdateJoinRequests approves or rejects pending join requests.
func (gh *GroupHandler) UpdateJoinRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	groupID := mux.Vars(r)["id"]
	var req struct {
		Action string   `json:"action"` // approve | reject
		JIDs   []string `json:"jids"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	var err error
	if req.Action == "approve" {
		err = gh.client.UpdateGroupJoinRequests(ctx, groupID, req.JIDs, whatsmeow.ParticipantChangeApprove)
	} else if req.Action == "reject" {
		err = gh.client.UpdateGroupJoinRequests(ctx, groupID, req.JIDs, whatsmeow.ParticipantChangeReject)
	} else {
		httpx.WriteError(w, http.StatusBadRequest, "action must be approve or reject")
		return
	}
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	gh.respondWithRefreshedGroup(w, r, groupID)
}

// LeaveGroup removes this account from the group.
func (gh *GroupHandler) LeaveGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	groupID := mux.Vars(r)["id"]
	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	if err := gh.client.LeaveGroup(ctx, groupID); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if gh.chatStore != nil {
		_ = gh.groups.MarkGroupLeft(groupID)
	}
	gh.broadcaster.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "left_group"})
	httpx.WriteSuccess(w, nil)
}

// respondWithRefreshedGroup refetches the group and returns the new snapshot.
func (gh *GroupHandler) respondWithRefreshedGroup(w http.ResponseWriter, r *http.Request, groupID string) {
	ctx, cancel := gh.groupCtx(r)
	defer cancel()
	info, err := gh.client.FetchGroupInfo(ctx, groupID)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	cache := whatsappInfra.BuildGroupCache(info, gh.client.OwnJIDs()...)
	if gh.chatStore != nil {
		_ = gh.groups.SaveGroupCache(cache)
		_ = gh.chatStore.UpdateChatName(groupID, cache.Name)
	}
	cache.MentionBots = chatmodel.InlineMentionBots()
	gh.broadcaster.BroadcastMessage("group_updated", map[string]interface{}{
		"chatId": groupID,
		"group":  cache,
	})
	httpx.WriteJSON(w, cache)
}
