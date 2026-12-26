package event_test

import (
	"testing"
	"time"

	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	chatevent "wa-bot/internal/modules/chat/event"
	groupmodel "wa-bot/internal/modules/group/model"
	"wa-bot/tests/testkit"
)

func communityEventFixture(t *testing.T) (*chatevent.WhatsAppEventHandler, *testkit.Stores) {
	h, stores, _ := flagsFixture(t)
	if err := stores.Communities.SaveJoinedGroups([]*groupmodel.GroupCache{
		{JID: "100@g.us", Name: "Store", IsCommunity: true, OwnRole: "admin"},
		{JID: "102@g.us", Name: "Support", OwnRole: "admin"},
	}); err != nil {
		t.Fatal(err)
	}
	return h, stores
}

func linkChange(kind waTypes.GroupLinkChangeType, jid string) *waTypes.GroupLinkChange {
	target, _ := waTypes.ParseJID(jid)
	return &waTypes.GroupLinkChange{Type: kind, Group: waTypes.GroupLinkTarget{JID: target}}
}

func TestLinkEventsConnectGroupAndCommunityFromEitherSide(t *testing.T) {
	for name, c := range map[string]struct {
		about string
		kind  waTypes.GroupLinkChangeType
		other string
	}{
		"told to the community": {"100@g.us", waTypes.GroupLinkChangeTypeSub, "102@g.us"},
		"told to the group":     {"102@g.us", waTypes.GroupLinkChangeTypeParent, "100@g.us"},
	} {
		t.Run(name, func(t *testing.T) {
			h, stores := communityEventFixture(t)
			about, _ := waTypes.ParseJID(c.about)
			h.HandleEvent(&events.GroupInfo{JID: about, Link: linkChange(c.kind, c.other)})
			if group, _ := stores.Groups.GetGroupCache("102@g.us"); group.CommunityJID != "100@g.us" {
				t.Fatalf("after link: %+v", group)
			}
			h.HandleEvent(&events.GroupInfo{JID: about, Unlink: linkChange(c.kind, c.other)})
			if group, _ := stores.Groups.GetGroupCache("102@g.us"); group.CommunityJID != "" {
				t.Fatalf("after unlink: %+v", group)
			}
		})
	}
}

func TestDeactivatedCommunityIsForgottenButItsGroupsStay(t *testing.T) {
	h, stores := communityEventFixture(t)
	if err := stores.Communities.SetGroupCommunity("102@g.us", "100@g.us"); err != nil {
		t.Fatal(err)
	}
	group, _ := waTypes.ParseJID("102@g.us")
	change := linkChange(waTypes.GroupLinkChangeTypeParent, "100@g.us")
	change.UnlinkReason = waTypes.GroupUnlinkReasonDelete
	h.HandleEvent(&events.GroupInfo{JID: group, Unlink: change})
	if stores.Groups.GetGroupKind("100@g.us").IsCommunity {
		t.Fatal("community should be gone")
	}
	if left, _ := stores.Groups.GetGroupCache("102@g.us"); left == nil || left.CommunityJID != "" || left.OwnRole != "admin" {
		t.Fatalf("group = %+v", left)
	}
}

func TestGroupSyncRunsOnceAndRetriesAfterAFailure(t *testing.T) {
	var sync chatevent.GroupSync
	now := time.Now()
	if !sync.Start(now) || sync.Start(now) {
		t.Fatal("should start exactly once")
	}
	sync.RetryAt(now.Add(time.Minute))
	if sync.Start(now) || !sync.Start(now.Add(2*time.Minute)) {
		t.Fatal("should wait before the retry")
	}
	sync.Reset()
	if !sync.Start(now) {
		t.Fatal("a newly paired account needs its own sync")
	}
}
