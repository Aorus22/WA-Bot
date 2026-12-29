package whatsapp_test

import (
	"testing"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"wa-bot/internal/platform/whatsapp"
)

func TestMarkForwardedConversation(t *testing.T) {
	msg := &waProto.Message{Conversation: proto.String("hello")}
	got := whatsapp.MarkForwarded(msg)
	et := got.GetExtendedTextMessage()
	if et == nil {
		t.Fatal("expected ExtendedTextMessage")
	}
	if et.GetText() != "hello" {
		t.Fatalf("got text %q, want hello", et.GetText())
	}
	ci := et.GetContextInfo()
	if !ci.GetIsForwarded() || ci.GetForwardingScore() != 1 {
		t.Fatalf("expected IsForwarded=true score=1, got %v score=%d", ci.GetIsForwarded(), ci.GetForwardingScore())
	}
}

func TestMarkForwardedClearsSourceQuoteAndExpiration(t *testing.T) {
	msg := &waProto.Message{
		ImageMessage: &waProto.ImageMessage{
			Caption: proto.String("pic"),
			ContextInfo: &waProto.ContextInfo{
				StanzaID:                  proto.String("old-id"),
				Participant:               proto.String("123@s.whatsapp.net"),
				QuotedMessage:             &waProto.Message{Conversation: proto.String("quoted")},
				RemoteJID:                 proto.String("group@g.us"),
				Expiration:                proto.Uint32(86400),
				EphemeralSettingTimestamp: proto.Int64(1000),
				ForwardingScore:           proto.Uint32(2),
			},
		},
	}
	got := whatsapp.MarkForwarded(msg)
	ci := got.GetImageMessage().GetContextInfo()
	if !ci.GetIsForwarded() || ci.GetForwardingScore() != 3 {
		t.Fatalf("expected IsForwarded=true score=3, got %v score=%d", ci.GetIsForwarded(), ci.GetForwardingScore())
	}
	if ci.StanzaID != nil || ci.Participant != nil || ci.QuotedMessage != nil || ci.RemoteJID != nil || ci.Expiration != nil || ci.EphemeralSettingTimestamp != nil {
		t.Fatalf("expected source-chat metadata cleared, got %+v", ci)
	}
}

func TestMarkForwardedUnwrapsContainers(t *testing.T) {
	msg := &waProto.Message{
		EphemeralMessage: &waProto.FutureProofMessage{
			Message: &waProto.Message{
				DocumentWithCaptionMessage: &waProto.FutureProofMessage{
					Message: &waProto.Message{
						DocumentMessage: &waProto.DocumentMessage{
							FileName: proto.String("deck.pptx"),
						},
					},
				},
			},
		},
	}
	got := whatsapp.MarkForwarded(msg)
	doc := got.GetDocumentMessage()
	if doc == nil {
		t.Fatalf("expected unwrapped DocumentMessage, got %+v", got)
	}
	ci := doc.GetContextInfo()
	if !ci.GetIsForwarded() || ci.GetForwardingScore() != 1 {
		t.Fatalf("expected IsForwarded=true score=1, got %v score=%d", ci.GetIsForwarded(), ci.GetForwardingScore())
	}
}
