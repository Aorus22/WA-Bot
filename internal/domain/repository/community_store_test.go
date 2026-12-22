package repository

import (
	"path/filepath"
	"testing"
)

const (
	testCommunity    = "100@g.us"
	testAnnouncement = "101@g.us"
	testSubgroup     = "102@g.us"
	testPlainGroup   = "103@g.us"
)

func communityFixture(t *testing.T) *MessageStore {
	t.Helper()
	store, err := NewMessageStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveJoinedGroups([]*GroupCache{
		{JID: testCommunity, Name: "Store", IsCommunity: true, OwnRole: "member"},
		{JID: testAnnouncement, Name: "Store", IsAnnouncement: true, Announce: true, CommunityJID: testCommunity, OwnRole: "member"},
		{JID: testSubgroup, Name: "Support", CommunityJID: testCommunity, OwnRole: "admin"},
		{JID: testPlainGroup, Name: "Family", OwnRole: "member"},
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCommunityListsItsGroupsAnnouncementFirst(t *testing.T) {
	communities, err := communityFixture(t).ListCommunities()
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
	store := communityFixture(t)
	for id, want := range map[string]string{
		testCommunity:           testAnnouncement,
		testAnnouncement:        testAnnouncement,
		testPlainGroup:          testPlainGroup,
		"628111@s.whatsapp.net": "628111@s.whatsapp.net",
	} {
		if got := store.AnnouncementTarget(id); got != want {
			t.Errorf("target of %s = %s, want %s", id, got, want)
		}
	}
}

func TestChatListHidesTheCommunityAndMarksItsGroups(t *testing.T) {
	store := communityFixture(t)
	if err := store.EnsureGroupChat(testCommunity, "Store"); err != nil {
		t.Fatal(err)
	}
	chats, err := store.GetChats()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Chat{}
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
	store := communityFixture(t)
	if err := store.SaveJoinedGroups([]*GroupCache{{JID: testPlainGroup, Name: "Family", OwnRole: "member"}}); err != nil {
		t.Fatal(err)
	}
	if communities, _ := store.ListCommunities(); len(communities) != 0 {
		t.Fatalf("communities = %+v", communities)
	}
	if group, err := store.GetGroupCache(testSubgroup); err != nil || group.OwnRole != "" {
		t.Fatalf("left group = %+v, %v", group, err)
	}
}

func TestRemovingACommunityKeepsItsGroups(t *testing.T) {
	store := communityFixture(t)
	if err := store.RemoveCommunity(testCommunity); err != nil {
		t.Fatal(err)
	}
	if store.GetGroupKind(testCommunity).IsCommunity {
		t.Fatal("community should be gone")
	}
	if group, err := store.GetGroupCache(testSubgroup); err != nil || group.CommunityJID != "" {
		t.Fatalf("subgroup = %+v, %v", group, err)
	}
}
