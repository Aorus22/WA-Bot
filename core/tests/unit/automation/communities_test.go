package automation_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"

	autosvc "wa-bot/internal/modules/automation/service"
	"wa-bot/internal/platform/storage"
)

type noFiles struct{ storage.StorageRepository }

func (noFiles) WorkFlush(context.Context) error { return nil }

func TestTriggerTestReportsCommunityActions(t *testing.T) {
	script := `
		local c = create_community("Store", "News")
		local g = create_group("Support", {"628111@s.whatsapp.net"}, c.jid)
		link_group(c.jid, g.jid)
		send_community(c.jid, "Welcome")
		send_comment(c.announcement_jid, "ID1", "me", "Thanks")
		send_reaction(msg.chat_id, msg.id, msg.sender, "👍")
		for _, x in ipairs(get_groups()) do
			if x.is_announcement then print("posts go to " .. x.jid .. " of " .. x.community_jid) end
		end
	`
	svc := autosvc.NewLuaService(nil, nil, nil, noFiles{}, nil, nil, nil)
	result, err := svc.TestTrigger(context.Background(), "hi", script, "hi")
	if err != nil {
		t.Fatal(err)
	}
	out := fmt.Sprint(result)
	for _, want := range []string{
		"create_community(name: Store)",
		"create_group(name: Support, participants: 628111@s.whatsapp.net, community: 11111@g.us)",
		"link_group(community: 11111@g.us, group: 12345@g.us)",
		"send_community(community: 11111@g.us, msg: Welcome)",
		"send_comment(to: 22222@g.us, id: ID1, author: me, msg: Thanks)",
		"send_reaction(",
		"posts go to 22222@g.us of 11111@g.us",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestEveryStubExistsAsARealFunction(t *testing.T) {
	names := func(register func(*lua.LState)) map[string]bool {
		L := lua.NewState()
		defer L.Close()
		before := map[string]bool{}
		L.G.Global.ForEach(func(k, _ lua.LValue) { before[k.String()] = true })
		register(L)
		added := map[string]bool{}
		L.G.Global.ForEach(func(k, _ lua.LValue) {
			if !before[k.String()] {
				added[k.String()] = true
			}
		})
		return added
	}
	real := names((&autosvc.LuaService{}).RegisterCommunities)
	stubs := names(func(L *lua.LState) { autosvc.RegisterCommunityStubs(L, func(string) {}) })
	for name := range stubs {
		if name != "get_groups" && !real[name] {
			t.Errorf("%s is only a stub", name)
		}
	}
	for name := range real {
		if !stubs[name] {
			t.Errorf("%s has no stub", name)
		}
	}
}
