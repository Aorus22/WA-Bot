package whatsapp_test

import (
	whatsapp "wa-bot/internal/platform/whatsapp"
	"context"
	"errors"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestBuildGroupCacheKnowsCommunitiesAndOurRoleByLID(t *testing.T) {
	parent := waTypes.NewJID("100", waTypes.GroupServer)
	info := &waTypes.GroupInfo{JID: waTypes.NewJID("101", waTypes.GroupServer)}
	info.IsDefaultSubGroup = true
	info.LinkedParentJID = parent
	info.Participants = []waTypes.GroupParticipant{
		{JID: waTypes.NewJID("555", waTypes.HiddenUserServer)},
		{JID: waTypes.NewJID("999", waTypes.HiddenUserServer), IsAdmin: true},
	}
	cache := whatsapp.BuildGroupCache(info, waTypes.NewJID("628111", waTypes.DefaultUserServer), waTypes.NewJID("999", waTypes.HiddenUserServer))
	if !cache.IsAnnouncement || cache.IsCommunity || cache.CommunityJID != "100@g.us" || cache.OwnRole != "admin" {
		t.Fatalf("cache = %+v", cache)
	}
	// Members without a phone number must not be taken for an unlinked us.
	if cache = whatsapp.BuildGroupCache(info); cache.OwnRole != "" {
		t.Fatalf("role without an account = %q", cache.OwnRole)
	}
}

func TestAnnouncementPostsCarryASecretButReactionsDoNot(t *testing.T) {
	post := &waProto.Message{Conversation: proto.String("hi")}
	whatsapp.StampSecret(post)
	secret := post.GetMessageContextInfo().GetMessageSecret()
	if len(secret) != 32 {
		t.Fatalf("secret = %x", secret)
	}
	whatsapp.StampSecret(post)
	if string(post.GetMessageContextInfo().GetMessageSecret()) != string(secret) {
		t.Fatal("an existing secret must be kept")
	}
	reaction := &waProto.Message{EncReactionMessage: &waProto.EncReactionMessage{}}
	whatsapp.StampSecret(reaction)
	if reaction.MessageContextInfo != nil {
		t.Fatal("reactions have no secret")
	}
}

func TestSetReplyContextTurnsACommentIntoAReply(t *testing.T) {
	msg := &waProto.Message{Conversation: proto.String("nice")}
	whatsapp.SetReplyContext(msg, "root", "628111@s.whatsapp.net")
	ext := msg.GetExtendedTextMessage()
	if ext.GetText() != "nice" || ext.GetContextInfo().GetStanzaID() != "root" || ext.GetContextInfo().GetParticipant() != "628111@s.whatsapp.net" {
		t.Fatalf("message = %v", msg)
	}
}

func TestAnnouncementReactionsAndCommentsCanBeOpenedAgain(t *testing.T) {
	ctx := context.Background()
	container, err := sqlstore.New(ctx, "sqlite3", "file:"+filepath.Join(t.TempDir(), "wa.db")+"?_foreign_keys=on", nil)
	if err != nil {
		t.Fatal(err)
	}
	device := container.NewDevice()
	pn := waTypes.NewJID("628111", waTypes.DefaultUserServer)
	device.ID, device.LID = &pn, waTypes.NewJID("999", waTypes.HiddenUserServer)
	device.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{}, AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64)}
	if err := device.Save(ctx); err != nil {
		t.Fatal(err)
	}
	w := whatsapp.NewWhatsAppClientWithCore(whatsmeow.NewClient(device, nil))
	chat := waTypes.NewJID("101", waTypes.GroupServer)
	admin := waTypes.NewJID("628222", waTypes.DefaultUserServer)
	// whatsmeow keeps the secret of an own post under the LID, and learns which
	// number that is on connect.
	if err := device.LIDs.PutLIDMapping(ctx, device.LID, pn); err != nil {
		t.Fatal(err)
	}
	for id, sender := range map[string]waTypes.JID{"theirs": admin, "ours": device.LID} {
		if err := device.MsgSecrets.PutMessageSecret(ctx, chat, sender, id, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	received := func(msg *waProto.Message) *events.Message {
		evt := &events.Message{Message: msg}
		evt.Info.Chat, evt.Info.Sender, evt.Info.IsGroup = chat, device.LID, true
		return evt
	}

	for id, author := range map[string]string{"theirs": admin.String(), "ours": "me"} {
		msg, err := w.BuildAnnouncementReaction(ctx, chat, id, "👍", author)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		reaction, err := w.CoreClient().DecryptReaction(ctx, received(msg))
		if err != nil || reaction.GetText() != "👍" {
			t.Fatalf("%s: reaction = %v, %v", id, reaction, err)
		}
		if got := msg.GetEncReactionMessage().GetTargetMessageKey().GetID(); got != id {
			t.Fatalf("target = %q, want %q", got, id)
		}
	}

	root, err := w.RootInfo(chat, "theirs", admin.String())
	if err != nil {
		t.Fatal(err)
	}
	enc, err := w.CoreClient().EncryptComment(ctx, root, &waProto.Message{Conversation: proto.String("nice")})
	if err != nil {
		t.Fatal(err)
	}
	if comment, err := w.CoreClient().DecryptComment(ctx, received(enc)); err != nil || comment.GetConversation() != "nice" {
		t.Fatalf("comment = %v, %v", comment, err)
	}

	if _, err := w.BuildAnnouncementReaction(ctx, chat, "older", "👍", admin.String()); !errors.Is(err, whatsmeow.ErrOriginalMessageSecretNotFound) {
		t.Fatalf("a post without a known secret should be reported, got %v", err)
	}
}
