package whatsapp

import (
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
)

// GetContextInfo extracts the ContextInfo embedded in any supported WhatsApp
// message payload variant.
func GetContextInfo(msg *waProto.Message) *waProto.ContextInfo {
	if msg == nil {
		return nil
	}
	if msg.ExtendedTextMessage != nil {
		return msg.ExtendedTextMessage.ContextInfo
	}
	if msg.ImageMessage != nil {
		return msg.ImageMessage.ContextInfo
	}
	if msg.VideoMessage != nil {
		return msg.VideoMessage.ContextInfo
	}
	if msg.AudioMessage != nil {
		return msg.AudioMessage.ContextInfo
	}
	if msg.DocumentMessage != nil {
		return msg.DocumentMessage.ContextInfo
	}
	if msg.StickerMessage != nil {
		return msg.StickerMessage.ContextInfo
	}
	if inner := msg.GetAudioStickerMessage().GetMessage(); inner != nil && inner.StickerMessage != nil {
		return inner.StickerMessage.ContextInfo
	}
	if msg.ContactMessage != nil {
		return msg.ContactMessage.ContextInfo
	}
	if msg.ContactsArrayMessage != nil {
		return msg.ContactsArrayMessage.ContextInfo
	}
	if msg.ListMessage != nil {
		return msg.ListMessage.ContextInfo
	}
	if msg.ButtonsMessage != nil {
		return msg.ButtonsMessage.ContextInfo
	}
	if msg.TemplateMessage != nil {
		return msg.TemplateMessage.ContextInfo
	}
	if msg.TemplateButtonReplyMessage != nil {
		return msg.TemplateButtonReplyMessage.ContextInfo
	}
	if msg.ButtonsResponseMessage != nil {
		return msg.ButtonsResponseMessage.ContextInfo
	}
	if msg.ListResponseMessage != nil {
		return msg.ListResponseMessage.ContextInfo
	}
	if msg.InteractiveResponseMessage != nil {
		return msg.InteractiveResponseMessage.ContextInfo
	}
	if msg.InteractiveMessage != nil {
		return msg.InteractiveMessage.ContextInfo
	}
	return nil
}
