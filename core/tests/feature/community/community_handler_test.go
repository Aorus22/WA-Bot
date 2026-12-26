package community_test

import (
	"testing"

	waTypes "go.mau.fi/whatsmeow/types"

	comhandler "wa-bot/internal/modules/community/handler"
	commod "wa-bot/internal/modules/community/model"
)

func TestCommunityGroupsFollowWhatsAppsList(t *testing.T) {
	target := func(user, name string, announcement bool) *waTypes.GroupLinkTarget {
		g := &waTypes.GroupLinkTarget{JID: waTypes.NewJID(user, waTypes.GroupServer)}
		g.Name = name
		g.IsDefaultSubGroup = announcement
		return g
	}
	groups := comhandler.MergeCommunityGroups(
		[]commod.CommunityGroup{
			{JID: "101@g.us", Name: "Store", IsAnnouncement: true, Joined: true, ReadOnly: true},
			{JID: "102@g.us", Name: "Old name", Joined: true, ParticipantCount: 4},
			{JID: "109@g.us", Name: "Unlinked", Joined: true},
		},
		[]*waTypes.GroupLinkTarget{target("104", "Not joined", false), target("102", "Support", false), target("101", "Store", true)},
	)
	if len(groups) != 3 {
		t.Fatalf("groups = %+v", groups)
	}
	if g := groups[0]; g.JID != "101@g.us" || !g.IsAnnouncement || !g.ReadOnly {
		t.Errorf("announcement = %+v", g)
	}
	if g := groups[1]; g.Name != "Support" || g.ParticipantCount != 4 || !g.Joined {
		t.Errorf("joined group = %+v", g)
	}
	if g := groups[2]; g.JID != "104@g.us" || g.Joined {
		t.Errorf("other group = %+v", g)
	}
}
