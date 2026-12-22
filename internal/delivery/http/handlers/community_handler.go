package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	waTypes "go.mau.fi/whatsmeow/types"

	"wa-bot/internal/domain/repository"
	whatsappInfra "wa-bot/internal/infrastructure/whatsapp"
)

// CommunityHandler exposes communities: their groups, members and settings.
// The community itself is a group too, so renaming it, changing its
// description or its photo goes through the /groups/{id} endpoints.
type CommunityHandler struct {
	*GroupHandler
}

func NewCommunityHandler(gh *GroupHandler) *CommunityHandler {
	return &CommunityHandler{GroupHandler: gh}
}

// ListCommunities returns the cached communities. ?refresh=true reads all
// joined groups from WhatsApp first.
func (ch *CommunityHandler) ListCommunities(w http.ResponseWriter, r *http.Request) {
	if ch.handler.msgRepo == nil {
		ch.handler.sendError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}
	if r.URL.Query().Get("refresh") == "true" {
		ctx, cancel := ch.groupCtx(r)
		defer cancel()
		groups, err := ch.handler.client.GetJoinedGroupCaches(ctx)
		if err != nil {
			ch.handler.sendError(w, http.StatusBadGateway, err.Error())
			return
		}
		if err := ch.handler.msgRepo.SaveJoinedGroups(groups); err != nil {
			ch.handler.sendError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ch.communitiesChanged()
	}
	communities, err := ch.handler.msgRepo.ListCommunities()
	if err != nil {
		ch.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ch.handler.sendJSON(w, communities)
}

// GetCommunity returns one community with all its groups, including the ones
// this account has not joined.
func (ch *CommunityHandler) GetCommunity(w http.ResponseWriter, r *http.Request) {
	ch.sendCommunity(w, r, mux.Vars(r)["id"])
}

// CommunityParticipants lists the members of all groups of a community.
func (ch *CommunityHandler) CommunityParticipants(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := ch.groupCtx(r)
	defer cancel()
	jids, err := ch.handler.client.GetCommunityParticipants(ctx, mux.Vars(r)["id"])
	if err != nil {
		ch.handler.sendError(w, http.StatusBadGateway, err.Error())
		return
	}
	ch.handler.sendJSON(w, ch.namedMembers(ctx, jids))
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
	if err := ch.handler.readJSON(r, &req); err != nil {
		ch.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		ch.handler.sendError(w, http.StatusBadRequest, "name is required")
		return
	}

	ctx, cancel := ch.groupCtx(r)
	defer cancel()
	info, err := ch.handler.client.CreateCommunity(ctx, req.Name)
	if err != nil {
		ch.handler.sendError(w, http.StatusBadGateway, err.Error())
		return
	}
	// The community exists from here on, so later failures are reported next
	// to it instead of failing the request.
	community := ch.saveNewGroup(info, "")
	if !community.IsCommunity && ch.handler.msgRepo != nil {
		community.IsCommunity = true
		_ = ch.handler.msgRepo.SaveGroupCache(community)
	}
	warnings := []string{}
	if description := strings.TrimSpace(req.Description); description != "" {
		if err := ch.handler.client.SetGroupDescription(ctx, community.JID, description); err != nil {
			warnings = append(warnings, "Description was not saved: "+err.Error())
		} else if ch.handler.msgRepo != nil {
			community.Description = description
			_ = ch.handler.msgRepo.SaveGroupCache(community)
		}
	}
	for _, group := range req.Groups {
		if err := ch.linkGroup(ctx, community.JID, group); err != nil {
			warnings = append(warnings, ch.groupName(group)+" was not added: "+err.Error())
		}
	}
	result := ch.loadCommunity(ctx, community.JID)
	ch.communitiesChanged()
	ch.handler.sendSuccess(w, map[string]interface{}{"community": result, "warnings": warnings})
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
	if err := ch.handler.readJSON(r, &req); err != nil {
		ch.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.JID == "" && req.Name == "" {
		ch.handler.sendError(w, http.StatusBadRequest, "jid of an existing group or name of a new one is required")
		return
	}

	ctx, cancel := ch.groupCtx(r)
	defer cancel()
	if req.JID != "" {
		if err := ch.linkGroup(ctx, communityID, req.JID); err != nil {
			ch.handler.sendError(w, http.StatusBadGateway, err.Error())
			return
		}
	} else {
		info, err := ch.handler.client.CreateCommunityGroup(ctx, communityID, req.Name, req.Participants)
		if err != nil {
			ch.handler.sendError(w, http.StatusBadGateway, err.Error())
			return
		}
		ch.saveNewGroup(info, communityID)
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
	ctx, cancel := ch.groupCtx(r)
	defer cancel()
	if err := ch.handler.client.UnlinkCommunityGroup(ctx, communityID, groupID); err != nil {
		ch.handler.sendError(w, http.StatusBadGateway, err.Error())
		return
	}
	if ch.handler.msgRepo != nil {
		_ = ch.handler.msgRepo.SetGroupCommunity(groupID, "")
	}
	ch.communitiesChanged()
	ch.sendCommunity(w, r, communityID)
}

func (ch *CommunityHandler) linkGroup(ctx context.Context, communityID, groupID string) error {
	if err := ch.handler.client.LinkCommunityGroup(ctx, communityID, groupID); err != nil {
		return err
	}
	if ch.handler.msgRepo != nil {
		return ch.handler.msgRepo.SetGroupCommunity(groupID, communityID)
	}
	return nil
}

func (ch *CommunityHandler) groupName(jid string) string {
	if ch.handler.msgRepo != nil {
		if group, err := ch.handler.msgRepo.GetGroupCache(jid); err == nil && group.Name != "" {
			return group.Name
		}
	}
	return jid
}

func (ch *CommunityHandler) communitiesChanged() {
	ch.handler.BroadcastMessage("chats_changed", map[string]interface{}{"reason": "communities_changed"})
}

func (ch *CommunityHandler) sendCommunity(w http.ResponseWriter, r *http.Request, id string) {
	ctx, cancel := ch.groupCtx(r)
	defer cancel()
	community := ch.loadCommunity(ctx, id)
	if community == nil {
		ch.handler.sendError(w, http.StatusNotFound, "Community not found")
		return
	}
	ch.handler.sendJSON(w, community)
}

// loadCommunity combines the cached community with WhatsApp's own list of its
// groups. It returns nil when the ID is not a known community.
func (ch *CommunityHandler) loadCommunity(ctx context.Context, id string) *repository.Community {
	repo := ch.handler.msgRepo
	if repo == nil {
		return nil
	}
	community := findCommunity(repo, id)
	if community == nil {
		info, err := ch.handler.client.FetchGroupInfo(ctx, id)
		if err != nil || !info.IsParent {
			return nil
		}
		cache := whatsappInfra.BuildGroupCache(info, ch.handler.client.OwnJIDs()...)
		_ = repo.SaveGroupCache(cache)
		community = &repository.Community{
			JID: cache.JID, Name: cache.Name, Description: cache.Description, OwnRole: cache.OwnRole,
			Groups: []repository.CommunityGroup{},
		}
	}
	if targets, err := ch.handler.client.GetCommunityGroups(ctx, id); err == nil {
		// A group WhatsApp created itself, like the announcement group, may
		// not be cached yet.
		added := false
		for _, target := range targets {
			if target.IsDefaultSubGroup && community.AnnouncementJID == "" {
				if info, err := ch.handler.client.FetchGroupInfo(ctx, target.JID.String()); err == nil {
					cache := whatsappInfra.BuildGroupCache(info, ch.handler.client.OwnJIDs()...)
					_ = repo.SaveGroupCache(cache)
					_ = repo.EnsureGroupChat(cache.JID, cache.Name)
					added = true
				}
			}
		}
		if added {
			if fresh := findCommunity(repo, id); fresh != nil {
				community = fresh
			}
		}
		community.Groups = mergeCommunityGroups(community.Groups, targets)
		for _, group := range community.Groups {
			if group.IsAnnouncement {
				community.AnnouncementJID = group.JID
			}
		}
	}
	if avatar, err := ch.handler.client.GetProfilePictureInfo(ctx, id); err == nil {
		community.Avatar = avatar
	}
	return community
}

func findCommunity(repo *repository.MessageStore, id string) *repository.Community {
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

// mergeCommunityGroups keeps the groups WhatsApp reports, with what the cache
// knows about the ones this account is in. Groups the account has not joined
// come last.
func mergeCommunityGroups(cached []repository.CommunityGroup, live []*waTypes.GroupLinkTarget) []repository.CommunityGroup {
	reported := make(map[string]*waTypes.GroupLinkTarget, len(live))
	for _, target := range live {
		reported[target.JID.String()] = target
	}
	groups := []repository.CommunityGroup{}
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
			groups = append(groups, repository.CommunityGroup{
				JID:            target.JID.String(),
				Name:           target.Name,
				IsAnnouncement: target.IsDefaultSubGroup,
			})
		}
	}
	return groups
}
