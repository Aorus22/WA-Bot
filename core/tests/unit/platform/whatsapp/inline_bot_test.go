package whatsapp_test

import (
	"testing"

	"go.mau.fi/whatsmeow"
	waTypes "go.mau.fi/whatsmeow/types"

	"wa-bot/internal/platform/whatsapp"
)

func TestInlineBotJID(t *testing.T) {
	group := waTypes.NewJID("120363000000000000", waTypes.GroupServer)
	person := waTypes.NewJID("628123456789", waTypes.DefaultUserServer)

	if got := whatsapp.InlineBotJID(group, []string{waTypes.NewMetaAIJID.String()}); got != waTypes.NewMetaAIJID {
		t.Fatalf("group + NewMetaAIJID = %v, want %v", got, waTypes.NewMetaAIJID)
	}
	if got := whatsapp.InlineBotJID(group, []string{waTypes.MetaAIJID.String()}); got != waTypes.NewMetaAIJID {
		t.Fatalf("group + legacy MetaAIJID = %v, want %v", got, waTypes.NewMetaAIJID)
	}
	if got := whatsapp.InlineBotJID(group, []string{person.String(), waTypes.NewMetaAIJID.String()}); got != waTypes.NewMetaAIJID {
		t.Fatalf("group + mixed mentions = %v, want %v", got, waTypes.NewMetaAIJID)
	}
	if got := whatsapp.InlineBotJID(group, []string{waTypes.MuseJID.String()}); !got.IsEmpty() {
		t.Fatalf("group + MuseJID = %v, want empty (only Meta AI supports inline mode)", got)
	}
	if got := whatsapp.InlineBotJID(group, []string{person.String()}); !got.IsEmpty() {
		t.Fatalf("group + person mention = %v, want empty", got)
	}
	if got := whatsapp.InlineBotJID(person, []string{waTypes.NewMetaAIJID.String()}); !got.IsEmpty() {
		t.Fatalf("DM + Meta AI mention = %v, want empty", got)
	}
	if got := whatsapp.InlineBotJID(waTypes.MuseJID, []string{waTypes.NewMetaAIJID.String()}); !got.IsEmpty() {
		t.Fatalf("bot DM = %v, want empty", got)
	}
}

func TestBotSendGuards(t *testing.T) {
	group := waTypes.NewJID("120363000000000000", waTypes.GroupServer)
	person := waTypes.NewJID("628123456789", waTypes.DefaultUserServer)

	if !whatsapp.ShouldSkipExpiration(waTypes.MuseJID, nil) {
		t.Fatal("Muse DM must skip disappearing expiration")
	}
	if !whatsapp.ShouldSkipExpiration(waTypes.NewMetaAIJID, nil) {
		t.Fatal("Meta AI DM must skip disappearing expiration")
	}
	if !whatsapp.ShouldSkipExpiration(waTypes.MetaAIJID, nil) {
		t.Fatal("legacy Meta AI DM must skip disappearing expiration")
	}
	if !whatsapp.ShouldSkipExpiration(group, []whatsmeow.SendRequestExtra{{InlineBotJID: waTypes.NewMetaAIJID}}) {
		t.Fatal("inline bot send in group must skip disappearing expiration")
	}
	if whatsapp.ShouldSkipExpiration(group, nil) {
		t.Fatal("ordinary group send must keep disappearing expiration")
	}
	if whatsapp.ShouldSkipExpiration(person, nil) {
		t.Fatal("ordinary DM send must keep disappearing expiration")
	}

	if !whatsapp.ShouldSkipLinkPreview(waTypes.MuseJID, waTypes.EmptyJID, false) {
		t.Fatal("Muse DM must skip link preview scraping")
	}
	if !whatsapp.ShouldSkipLinkPreview(group, waTypes.NewMetaAIJID, false) {
		t.Fatal("inline bot send must skip link preview scraping")
	}
	if !whatsapp.ShouldSkipLinkPreview(person, waTypes.EmptyJID, true) {
		t.Fatal("noPreview must skip link preview scraping")
	}
	if whatsapp.ShouldSkipLinkPreview(person, waTypes.EmptyJID, false) {
		t.Fatal("ordinary DM must keep link preview scraping")
	}
}
