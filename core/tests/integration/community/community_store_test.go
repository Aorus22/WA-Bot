package community_test

import (
	"fmt"
	"testing"

	chatrepo "wa-bot/internal/modules/chat/repository"
	groupmodel "wa-bot/internal/modules/group/model"
	"wa-bot/tests/testkit"
)

const (
	testCommunity    = "100@g.us"
	testAnnouncement = "101@g.us"
	testSubgroup     = "102@g.us"
	testPlainGroup   = "103@g.us"
)

func communityFixture(t *testing.T) *testkit.Stores {
	t.Helper()
	stores := testkit.NewMessageStore(t)
	if err := stores.Communities.SaveJoinedGroups([]*groupmodel.GroupCache{
		{JID: testCommunity, Name: "Store", IsCommunity: true, OwnRole: "member"},
		{JID: testAnnouncement, Name: "Store", IsAnnouncement: true, Announce: true, CommunityJID: testCommunity, OwnRole: "member"},
		{JID: testSubgroup, Name: "Support", CommunityJID: testCommunity, OwnRole: "admin"},
		{JID: testPlainGroup, Name: "Family", OwnRole: "member"},
	}); err != nil {
		t.Fatal(err)
	}
	return stores
}

func TestCommunityListsItsGroupsAnnouncementFirst(t *testing.T) {
	communities, err := communityFixture(t).Communities.ListCommunities()
	if err != nil {
		t.Fatal(err)
	}
	if len(communities) != 1 || communities[0].AnnouncementJID != testAnnouncement || len(communities[0].Groups) != 2 {
		t.Fatalf("communities = %+v", communities)
	}
	first, second := communities[0].Groups[0], communities[0].Groups[1]
	if first.JID != testAnnouncement || !first.ReadOnly || !first.Joined || second.JID != testSubgroup || second.ReadOnly {
		t.Fatalf("groups = %+v", communities[0].Groups)
	}
}

func TestPostsToACommunityGoToItsAnnouncementGroup(t *testing.T) {
	stores := communityFixture(t)
	for id, want := range map[string]string{
		testCommunity:           testAnnouncement,
		testAnnouncement:        testAnnouncement,
		testPlainGroup:          testPlainGroup,
		"628111@s.whatsapp.net": "628111@s.whatsapp.net",
	} {
		if got := stores.Groups.AnnouncementTarget(id); got != want {
			t.Errorf("target of %s = %s, want %s", id, got, want)
		}
	}
}

func TestChatListHidesTheCommunityAndMarksItsGroups(t *testing.T) {
	stores := communityFixture(t)
	if err := stores.Groups.EnsureGroupChat(testCommunity, "Store"); err != nil {
		t.Fatal(err)
	}
	chats, err := stores.Messages.GetChats()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]chatrepo.Chat{}
	for _, chat := range chats {
		byID[chat.ID] = chat
	}
	if _, ok := byID[testCommunity]; ok {
		t.Fatal("the community has no messages and must not be a chat")
	}
	news := byID[testAnnouncement]
	if !news.IsAnnouncement || !news.ReadOnly || news.CommunityJID != testCommunity || news.CommunityName != "Store" {
		t.Fatalf("announcement chat = %+v", news)
	}
	if support := byID[testSubgroup]; support.CommunityJID != testCommunity || support.ReadOnly || support.IsAnnouncement {
		t.Fatalf("subgroup chat = %+v", support)
	}
	if _, ok := byID[testPlainGroup]; ok {
		t.Fatal("a quiet group outside a community should not be added")
	}
}

func TestGroupsMissingFromTheJoinedListWereLeft(t *testing.T) {
	stores := communityFixture(t)
	if err := stores.Communities.SaveJoinedGroups([]*groupmodel.GroupCache{{JID: testPlainGroup, Name: "Family", OwnRole: "member"}}); err != nil {
		t.Fatal(err)
	}
	if communities, _ := stores.Communities.ListCommunities(); len(communities) != 0 {
		t.Fatalf("communities = %+v", communities)
	}
	if group, err := stores.Groups.GetGroupCache(testSubgroup); err != nil || group.OwnRole != "" {
		t.Fatalf("left group = %+v, %v", group, err)
	}
}

func TestRemovingACommunityKeepsItsGroups(t *testing.T) {
	stores := communityFixture(t)
	if err := stores.Communities.RemoveCommunity(testCommunity); err != nil {
		t.Fatal(err)
	}
	if stores.Groups.GetGroupKind(testCommunity).IsCommunity {
		t.Fatal("community should be gone")
	}
	if group, err := stores.Groups.GetGroupCache(testSubgroup); err != nil || group.CommunityJID != "" {
		t.Fatalf("subgroup = %+v, %v", group, err)
	}
}

func TestBatchNamesAndUnchangedGroupCache(t *testing.T) {
	stores := testkit.NewMessageStore(t)
	db := stores.Messages.SharedDB().DB()
	if _, err := db.Exec(`INSERT INTO contacts(id,jid,name) VALUES('a','a','Saved');
 INSERT INTO lid_mapping(lid,pn_jid) VALUES('b@lid','b@s.whatsapp.net');
 INSERT INTO messages(id,chat_id,sender_id,sender_name,timestamp) VALUES
 ('1','x','a','Other',1),('2','x','b@lid','Older',2),('3','x','b@s.whatsapp.net','Latest',3)`); err != nil {
		t.Fatal(err)
	}
	g := &groupmodel.GroupCache{JID: testPlainGroup, OwnRole: "member", Participants: []groupmodel.GroupParticipantInfo{
		{JID: "a"}, {JID: "b@lid"}, {JID: "a", Name: "Provided"}, {JID: "missing"}}}
	for i := 0; i < 420; i++ {
		g.Participants = append(g.Participants, groupmodel.GroupParticipantInfo{JID: fmt.Sprintf("missing%d", i)})
	}
	save := func() {
		t.Helper()
		if err := stores.Communities.SaveJoinedGroups([]*groupmodel.GroupCache{g}); err != nil {
			t.Fatal(err)
		}
	}
	save()
	for i, want := range []string{"Saved", "Latest", "Provided", ""} {
		if g.Participants[i].Name != want {
			t.Fatalf("participant %d got %q", i, g.Participants[i].Name)
		}
	}
	if _, err := db.Exec("UPDATE group_cache SET updated_at=42"); err != nil {
		t.Fatal(err)
	}
	save()
	cached, err := stores.Groups.GetGroupCache(g.JID)
	if err != nil || cached.UpdatedAt != 42 {
		t.Fatalf("unchanged group rewritten: %v", err)
	}
	g.Name = "Renamed"
	save()
	cached, err = stores.Groups.GetGroupCache(g.JID)
	if err != nil || cached.Name != g.Name {
		t.Fatalf("changed group not updated: %v", err)
	}
}
