package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
	waTypes "go.mau.fi/whatsmeow/types"
)

const groupCallTimeout = 30 * time.Second

// RegisterCommunities exposes community helpers on the Lua state.
func (s *LuaService) RegisterCommunities(L *lua.LState) { s.registerCommunities(L) }

// RegisterCommunityStubs exposes dry-run community stubs on the Lua state.
func RegisterCommunityStubs(L *lua.LState, record func(string)) { registerCommunityStubs(L, record) }

func (s *LuaService) registerCommunities(L *lua.LState) {
	for name, fn := range map[string]lua.LGFunction{
		"get_communities":            s.luaGetCommunities,
		"get_subgroups":              s.luaGetSubgroups,
		"get_community_participants": s.luaGetCommunityParticipants,
		"create_community":           s.luaCreateCommunity,
		"create_group":               s.luaCreateGroup,
		"link_group":                 s.luaLinkGroup,
		"unlink_group":               s.luaUnlinkGroup,
		"send_community":             s.luaSendCommunity,
		"send_reaction":              s.luaSendReaction,
		"send_comment":               s.luaSendComment,
	} {
		L.SetGlobal(name, L.NewFunction(fn))
	}
}

func pushNilErr(L *lua.LState, err error) int {
	L.Push(lua.LNil)
	L.Push(lua.LString(err.Error()))
	return 2
}

// pushErr returns the error text of an action, or nothing when it worked.
func pushErr(L *lua.LState, err error) int {
	if err == nil {
		return 0
	}
	L.Push(lua.LString(err.Error()))
	return 1
}

func groupTable(L *lua.LState, g *waTypes.GroupInfo) *lua.LTable {
	community := ""
	if !g.LinkedParentJID.IsEmpty() {
		community = g.LinkedParentJID.String()
	}
	t := L.NewTable()
	t.RawSetString("jid", lua.LString(g.JID.String()))
	t.RawSetString("name", lua.LString(g.Name))
	t.RawSetString("announce", lua.LBool(g.IsAnnounce))
	t.RawSetString("is_community", lua.LBool(g.IsParent))
	t.RawSetString("is_announcement", lua.LBool(g.IsDefaultSubGroup))
	t.RawSetString("community_jid", lua.LString(community))
	return t
}

// luaStrings reads an optional list of strings, or a single string.
func luaStrings(v lua.LValue) []string {
	var out []string
	add := func(v lua.LValue) {
		if s, ok := v.(lua.LString); ok && strings.TrimSpace(string(s)) != "" {
			out = append(out, strings.TrimSpace(string(s)))
		}
	}
	if t, ok := v.(*lua.LTable); ok {
		t.ForEach(func(_, item lua.LValue) { add(item) })
	} else {
		add(v)
	}
	return out
}

func communityTables(L *lua.LState, groups []*waTypes.GroupInfo) *lua.LTable {
	announcements := map[string]string{}
	for _, g := range groups {
		if g.IsDefaultSubGroup && !g.LinkedParentJID.IsEmpty() {
			announcements[g.LinkedParentJID.String()] = g.JID.String()
		}
	}
	list := L.NewTable()
	for _, g := range groups {
		if !g.IsParent {
			continue
		}
		t := L.NewTable()
		t.RawSetString("jid", lua.LString(g.JID.String()))
		t.RawSetString("name", lua.LString(g.Name))
		t.RawSetString("description", lua.LString(g.Topic))
		t.RawSetString("announcement_jid", lua.LString(announcements[g.JID.String()]))
		list.Append(t)
	}
	return list
}

func (s *LuaService) luaGetCommunities(L *lua.LState) int {
	groups, err := s.waClient.GetJoinedGroups()
	if err != nil {
		return pushNilErr(L, err)
	}
	L.Push(communityTables(L, groups))
	return 1
}

func (s *LuaService) luaGetSubgroups(L *lua.LState) int {
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	groups, err := s.waClient.GetCommunityGroups(ctx, L.CheckString(1))
	if err != nil {
		return pushNilErr(L, err)
	}
	list := L.NewTable()
	for _, g := range groups {
		t := L.NewTable()
		t.RawSetString("jid", lua.LString(g.JID.String()))
		t.RawSetString("name", lua.LString(g.Name))
		t.RawSetString("is_announcement", lua.LBool(g.IsDefaultSubGroup))
		list.Append(t)
	}
	L.Push(list)
	return 1
}

func (s *LuaService) luaGetCommunityParticipants(L *lua.LState) int {
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	members, err := s.waClient.GetCommunityParticipants(ctx, L.CheckString(1))
	if err != nil {
		return pushNilErr(L, err)
	}
	list := L.NewTable()
	for _, jid := range members {
		t := L.NewTable()
		t.RawSetString("jid", lua.LString(jid.String()))
		list.Append(t)
	}
	L.Push(list)
	return 1
}

func (s *LuaService) luaCreateCommunity(L *lua.LState) int {
	name, description := L.CheckString(1), strings.TrimSpace(L.OptString(2, ""))
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	info, err := s.waClient.CreateCommunity(ctx, name)
	if err != nil {
		return pushNilErr(L, err)
	}
	jid := info.JID.String()
	t := L.NewTable()
	t.RawSetString("jid", lua.LString(jid))
	t.RawSetString("name", lua.LString(info.Name))
	// The community exists now, so what fails below is returned next to it.
	var problems []string
	if description != "" {
		if err := s.waClient.SetGroupDescription(ctx, jid, description); err != nil {
			problems = append(problems, "description: "+err.Error())
		}
	}
	announcement, err := s.waClient.AnnouncementGroup(ctx, jid)
	if err != nil {
		problems = append(problems, "announcement group: "+err.Error())
	}
	t.RawSetString("announcement_jid", lua.LString(announcement))
	L.Push(t)
	if len(problems) == 0 {
		return 1
	}
	L.Push(lua.LString(strings.Join(problems, "; ")))
	return 2
}

func (s *LuaService) luaCreateGroup(L *lua.LState) int {
	name, participants, community := L.CheckString(1), luaStrings(L.Get(2)), L.OptString(3, "")
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	var info *waTypes.GroupInfo
	var err error
	if community != "" {
		info, err = s.waClient.CreateCommunityGroup(ctx, community, name, participants)
	} else if len(participants) == 0 {
		err = fmt.Errorf("a group outside a community needs at least one participant")
	} else {
		info, err = s.waClient.CreateGroup(ctx, name, participants)
	}
	if err != nil {
		return pushNilErr(L, err)
	}
	L.Push(groupTable(L, info))
	return 1
}

func (s *LuaService) luaLinkGroup(L *lua.LState) int {
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	return pushErr(L, s.waClient.LinkCommunityGroup(ctx, L.CheckString(1), L.CheckString(2)))
}

func (s *LuaService) luaUnlinkGroup(L *lua.LState) int {
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	return pushErr(L, s.waClient.UnlinkCommunityGroup(ctx, L.CheckString(1), L.CheckString(2)))
}

func (s *LuaService) luaSendCommunity(L *lua.LState) int {
	community, text := L.CheckString(1), L.CheckString(2)
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	target, err := s.waClient.AnnouncementGroup(ctx, community)
	if err == nil {
		_, err = s.waClient.SendMessage(ctx, target, text, true)
	}
	return pushErr(L, err)
}

func (s *LuaService) luaSendReaction(L *lua.LState) int {
	target, msgID, author, emoji := L.CheckString(1), L.CheckString(2), L.CheckString(3), L.CheckString(4)
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	return pushErr(L, s.waClient.SendReaction(ctx, target, msgID, emoji, author))
}

func (s *LuaService) luaSendComment(L *lua.LState) int {
	target, msgID, author, text := L.CheckString(1), L.CheckString(2), L.CheckString(3), L.CheckString(4)
	ctx, cancel := context.WithTimeout(context.Background(), groupCallTimeout)
	defer cancel()
	_, err := s.waClient.SendComment(ctx, target, msgID, author, text, nil, true)
	return pushErr(L, err)
}

// registerCommunityStubs gives trigger tests the same functions without
// touching WhatsApp; what would have been done goes to report.
func registerCommunityStubs(L *lua.LState, report func(string)) {
	const community, announcement, group = "11111@g.us", "22222@g.us", "12345@g.us"
	jid := func(s string) waTypes.JID {
		j, _ := waTypes.ParseJID(s)
		return j
	}
	info := func(id, name string) *waTypes.GroupInfo {
		g := &waTypes.GroupInfo{JID: jid(id)}
		g.Name = name
		return g
	}
	parent := info(community, "Test Community")
	parent.IsParent = true
	news := info(announcement, "Test Community")
	news.IsDefaultSubGroup, news.IsAnnounce, news.LinkedParentJID = true, true, jid(community)
	member := info(group, "Test Group")
	member.LinkedParentJID = jid(community)

	list := func(L *lua.LState, groups ...*waTypes.GroupInfo) int {
		t := L.NewTable()
		for _, g := range groups {
			t.Append(groupTable(L, g))
		}
		L.Push(t)
		return 1
	}
	action := func(name string, args ...string) lua.LGFunction {
		return func(L *lua.LState) int {
			parts := make([]string, len(args))
			for i, arg := range args {
				parts[i] = arg + ": " + L.CheckString(i+1)
			}
			report(fmt.Sprintf("Action: %s(%s)", name, strings.Join(parts, ", ")))
			return 0
		}
	}
	for name, fn := range map[string]lua.LGFunction{
		"get_groups": func(L *lua.LState) int { return list(L, member, parent, news) },
		"get_communities": func(L *lua.LState) int {
			L.Push(communityTables(L, []*waTypes.GroupInfo{parent, news}))
			return 1
		},
		"get_subgroups": func(L *lua.LState) int { L.CheckString(1); return list(L, news, member) },
		"get_community_participants": func(L *lua.LState) int {
			L.CheckString(1)
			t, p := L.NewTable(), L.NewTable()
			p.RawSetString("jid", lua.LString("628123456789@s.whatsapp.net"))
			t.Append(p)
			L.Push(t)
			return 1
		},
		"create_community": func(L *lua.LState) int {
			name := L.CheckString(1)
			report(fmt.Sprintf("Action: create_community(name: %s)", name))
			t := L.NewTable()
			t.RawSetString("jid", lua.LString(community))
			t.RawSetString("name", lua.LString(name))
			t.RawSetString("announcement_jid", lua.LString(announcement))
			L.Push(t)
			return 1
		},
		"create_group": func(L *lua.LState) int {
			created := info(group, L.CheckString(1))
			report(fmt.Sprintf("Action: create_group(name: %s, participants: %s, community: %s)",
				created.Name, strings.Join(luaStrings(L.Get(2)), " "), L.OptString(3, "")))
			created.LinkedParentJID = jid(L.OptString(3, ""))
			L.Push(groupTable(L, created))
			return 1
		},
		"link_group":     action("link_group", "community", "group"),
		"unlink_group":   action("unlink_group", "community", "group"),
		"send_community": action("send_community", "community", "msg"),
		"send_reaction":  action("send_reaction", "to", "id", "author", "emoji"),
		"send_comment":   action("send_comment", "to", "id", "author", "msg"),
	} {
		L.SetGlobal(name, L.NewFunction(fn))
	}
}
