package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	waTypes "go.mau.fi/whatsmeow/types"

	"wa-bot/internal/modules/community/model"
	comrepo "wa-bot/internal/modules/community/repository"
	grouphandler "wa-bot/internal/modules/group/handler"
	grouprepo "wa-bot/internal/modules/group/repository"
	"wa-bot/internal/platform/httpx"
	whatsappInfra "wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

// CommunityHandler exposes communities: their groups, members and settings.
// The community itself is a group too, so renaming it, changing its
// description or its photo goes through the /groups/{id} endpoints.
type CommunityHandler struct {
	*grouphandler.GroupHandler
	communities *comrepo.Store
	groups      *grouprepo.Store
	client      *whatsappInfra.WhatsAppClient
	broadcaster ws.Broadcaster
}

func NewCommunityHandler(
	gh *grouphandler.GroupHandler,
	communities *comrepo.Store,
	groups *grouprepo.Store,
	client *whatsappInfra.WhatsAppClient,
	broadcaster ws.Broadcaster,
) *CommunityHandler {
	return &CommunityHandler{
		GroupHandler: gh,
		communities:  communities,
		groups:       groups,
		client:       client,
		broadcaster:  broadcaster,
	}
}

// ListCommunities returns the cached communities. ?refresh=true reads all
// joined groups from WhatsApp first.
func (ch *CommunityHandler) ListCommunities(w http.ResponseWriter, r *http.Request) {
	if ch.communities == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}
	if r.URL.Query().Get("refresh") == "true" {
		ctx, cancel := ch.GroupCtx(r)
		defer cancel()
		groups, err := ch.client.GetJoinedGroupCaches(ctx)
		if err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
		if err := ch.communities.SaveJoinedGroups(groups); err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ch.communitiesChanged()
	}
	communities, err := ch.communities.ListCommunities()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, communities)
}

// GetCommunity returns one community with all its groups, including the ones
// this account has not joined.
func (ch *CommunityHandler) GetCommunity(w http.ResponseWriter, r *http.Request) {
	ch.sendCommunity(w, r, mux.Vars(r)["id"])
}

// CommunityParticipants lists the members of all groups of a community.
func (ch *CommunityHandler) CommunityParticipants(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := ch.GroupCtx(r)
	defer cancel()
	jids, err := ch.client.GetCommunityParticipants(ctx, mux.Vars(r)["id"])
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	httpx.WriteJSON(w, ch.NamedMembers(ctx, jids))
}

// CreateCommunity creates a community and links the given groups to it.
func (ch *CommunityHandler) CreateCommunity(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Groups      []string `json:"groups"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "name is required")
		return
	}

	ctx, cancel := ch.GroupCtx(r)
	defer cancel()
	info, err := ch.client.CreateCommunity(ctx, req.Name)
	if err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	// The community exists from here on, so later failures are reported next
	// to it instead of failing the request.
	community := ch.SaveNewGroup(info, "")
	if !community.IsCommunity && ch.communities != nil {
		community.IsCommunity = true
		_ = ch.groups.SaveGroupCache(community)
	}
	warnings := []string{}
	if description := strings.TrimSpace(req.Description); description != "" {
		if err := ch.client.SetGroupDescription(ctx, community.JID, description); err != nil {
			warnings = append(warnings, "Description was not saved: "+err.Error())
		} else if ch.communities != nil {
			community.Description = description
			_ = ch.groups.SaveGroupCache(community)
		}
	}
	for _, group := range req.Groups {
		if err := ch.linkGroup(ctx, community.JID, group); err != nil {
			warnings = append(warnings, ch.groupName(group)+" was not added: "+err.Error())
		}
	}
	result := ch.loadCommunity(ctx, community.JID)
	ch.communitiesChanged()
	httpx.WriteSuccess(w, map[string]interface{}{"community": result, "warnings": warnings})
}

// AddGroup links an existing group ({"jid"}) to the community, or creates a
// new one in it ({"name", "participants"}).
func (ch *CommunityHandler) AddGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	communityID := mux.Vars(r)["id"]
	var req struct {
		JID          string   `json:"jid"`
		Name         string   `json:"name"`
		Participants []string `json:"participants"`
	}
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.JID == "" && req.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "jid of an existing group or name of a new one is required")
		return
	}

	ctx, cancel := ch.GroupCtx(r)
	defer cancel()
	if req.JID != "" {
		if err := ch.linkGroup(ctx, communityID, req.JID); err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
	} else {
		info, err := ch.client.CreateCommunityGroup(ctx, communityID, req.Name, req.Participants)
		if err != nil {
			httpx.WriteError(w, http.StatusBadGateway, err.Error())
			return
		}
		ch.SaveNewGroup(info, communityID)
	}
	ch.communitiesChanged()
	ch.sendCommunity(w, r, communityID)
}

// RemoveGroup unlinks a group from the community. The group itself remains.
func (ch *CommunityHandler) RemoveGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}
	communityID, groupID := mux.Vars(r)["id"], mux.Vars(r)["groupId"]
	ctx, cancel := ch.GroupCtx(r)
	defer cancel()
	if err := ch.client.UnlinkCommunityGroup(ctx, communityID, groupID); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	if ch.communities != nil {
		_ = ch.communities.SetGroupCommunity(groupID, "")
	}
	ch.communitiesChanged()
	ch.sendCommunity(w, r, communityID)
}

func (ch *CommunityHandler) linkGroup(ctx context.Context, communityID, groupID string) error {
	if err := ch.client.LinkCommunityGroup(ctx, communityID, groupID); err != nil {
		return err
	}
	if ch.communities != nil {
		return ch.communities.SetGroupCommunity(groupID, communityID)
	}
	return nil
}

func (ch *CommunityHandler) groupName(jid string) string {
	if ch.communities != nil {
		if group, err := ch.groups.GetGroupCache(jid); err == nil && group.Name != "" {
			return group.Name
		}
	}
	return jid
}

func (ch *CommunityHandler) communitiesChanged() {
	ch.broadcaster.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "communities_changed"})
}

func (ch *CommunityHandler) sendCommunity(w http.ResponseWriter, r *http.Request, id string) {
	ctx, cancel := ch.GroupCtx(r)
	defer cancel()
	community := ch.loadCommunity(ctx, id)
	if community == nil {
		httpx.WriteError(w, http.StatusNotFound, "Community not found")
		return
	}
	httpx.WriteJSON(w, community)
}

// loadCommunity combines the cached community with WhatsApp's own list of its
// groups. It returns nil when the ID is not a known community.
func (ch *CommunityHandler) loadCommunity(ctx context.Context, id string) *model.Community {
	repo := ch.groups
	if repo == nil {
		return nil
	}
	community := findCommunity(ch.communities, id)
	if community == nil {
		info, err := ch.client.FetchGroupInfo(ctx, id)
		if err != nil || !info.IsParent {
			return nil
		}
		cache := whatsappInfra.BuildGroupCache(info, ch.client.OwnJIDs()...)
		_ = repo.SaveGroupCache(cache)
		community = &model.Community{
			JID: cache.JID, Name: cache.Name, Description: cache.Description, OwnRole: cache.OwnRole,
			Groups: []model.CommunityGroup{},
		}
	}
	if targets, err := ch.client.GetCommunityGroups(ctx, id); err == nil {
		// A group WhatsApp created itself, like the announcement group, may
		// not be cached yet.
		added := false
		for _, target := range targets {
			if target.IsDefaultSubGroup && community.AnnouncementJID == "" {
				if info, err := ch.client.FetchGroupInfo(ctx, target.JID.String()); err == nil {
					cache := whatsappInfra.BuildGroupCache(info, ch.client.OwnJIDs()...)
					_ = repo.SaveGroupCache(cache)
					_ = repo.EnsureGroupChat(cache.JID, cache.Name)
					added = true
				}
			}
		}
		if added {
			if fresh := findCommunity(ch.communities, id); fresh != nil {
				community = fresh
			}
		}
		community.Groups = MergeCommunityGroups(community.Groups, targets)
		for _, group := range community.Groups {
			if group.IsAnnouncement {
				community.AnnouncementJID = group.JID
			}
		}
	}
	if avatar, err := ch.client.GetProfilePictureInfo(ctx, id); err == nil {
		community.Avatar = avatar
	}
	return community
}

func findCommunity(repo *comrepo.Store, id string) *model.Community {
	communities, err := repo.ListCommunities()
	if err != nil {
		return nil
	}
	for i := range communities {
		if communities[i].JID == id {
			return &communities[i]
		}
	}
	return nil
}

// MergeCommunityGroups keeps the groups WhatsApp reports, with what the cache
// knows about the ones this account is in. Groups the account has not joined
// come last.
func MergeCommunityGroups(cached []model.CommunityGroup, live []*waTypes.GroupLinkTarget) []model.CommunityGroup {
	reported := make(map[string]*waTypes.GroupLinkTarget, len(live))
	for _, target := range live {
		reported[target.JID.String()] = target
	}
	groups := []model.CommunityGroup{}
	for _, group := range cached {
		target, ok := reported[group.JID]
		if !ok {
			continue
		}
		delete(reported, group.JID)
		if target.Name != "" {
			group.Name = target.Name
		}
		group.IsAnnouncement = group.IsAnnouncement || target.IsDefaultSubGroup
		groups = append(groups, group)
	}
	for _, target := range live {
		if _, ok := reported[target.JID.String()]; ok {
			groups = append(groups, model.CommunityGroup{
				JID:            target.JID.String(),
				Name:           target.Name,
				IsAnnouncement: target.IsDefaultSubGroup,
			})
		}
	}
	return groups
}
