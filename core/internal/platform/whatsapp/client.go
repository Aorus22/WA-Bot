package whatsapp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/purpshell/meowcaller"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	waBinary "go.mau.fi/whatsmeow/binary"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	chatmodel "wa-bot/internal/modules/chat/model"
	contactmodel "wa-bot/internal/modules/contact/model"
	groupmodel "wa-bot/internal/modules/group/model"
)

type MessageLogger interface {
	LogSentMessage(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string)
}

type MentionMessageLogger interface {
	LogSentMessageWithMentions(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string)
}

// LinkPreviewMessageLogger lets the logger persist the preview card attached
// to an outgoing text so our own side renders it too.
type LinkPreviewMessageLogger interface {
	LogSentMessageWithPreview(msgID, chatID, from, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string, preview *LinkPreview)
}

// DisappearingLookup reports a chat's disappearing-messages timer in seconds
// (0 = off) so outgoing messages carry it like the official clients do.
type DisappearingLookup interface {
	ChatDisappearingSecs(chatID string) uint32
}

type QREvent struct {
	Event string
	Code  string
}

type WhatsAppClient struct {
	client     *whatsmeow.Client
	callClient *meowcaller.Client
	logLevel   string
	dbURL      string
	dbLog      waLog.Logger
	container  *sqlstore.Container
	logger     MessageLogger

	// handlers are re-attached to the fresh whatsmeow client created by
	// ResetSession after a logout.
	handlersMu sync.Mutex
	handlers   []func(event interface{})

	// presenceIdle turns the account back offline once nobody has been
	// watching a one-to-one chat for presenceIdleAfter.
	presenceMu   sync.Mutex
	presenceIdle *time.Timer

	// watchdogStop stops the sleep/wake reconnect watchdog on Disconnect or ResetSession.
	watchdogMu   sync.Mutex
	watchdogStop context.CancelFunc

	appStateMutationMu      sync.Mutex
	appStateRecoveryMu      sync.Mutex
	appStateRecoveryWaiters map[appstate.WAPatchName][]chan struct{}
}

func refreshWAVersion() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	latestVer, err := whatsmeow.GetLatestVersion(ctx, nil)
	if err != nil {
		fmt.Printf("[WA_VERSION] Failed to fetch latest WhatsApp Web version, using bundled: %v\n", err)
		return
	}
	waStore.SetWAVersion(*latestVer)
	fmt.Printf("[WA_VERSION] Using WhatsApp Web version %s\n", latestVer.String())
}

// NewWhatsAppClientWithCore wraps an existing whatsmeow client (useful for unit tests).
func NewWhatsAppClientWithCore(client *whatsmeow.Client) *WhatsAppClient {
	return &WhatsAppClient{client: client}
}

func NewWhatsAppClient(dbURL string, logLevel string, dbLog waLog.Logger) (*WhatsAppClient, error) {
	refreshWAVersion()
	container, err := sqlstore.New(context.Background(), "sqlite3", dbURL, dbLog)
	if err != nil {
		return nil, err
	}
	deviceStore, err := container.GetFirstDevice(context.Background())
	if err != nil {
		return nil, err
	}
	client := whatsmeow.NewClient(deviceStore, waLog.Stdout("Client", logLevel, true))
	// Pairing history is downloaded by our staging service. Keeping this true
	// prevents whatsmeow from dispatching it straight into the visible message
	// pipeline before the user clicks Sync in Settings.
	client.ManualHistorySyncDownload = true
	// App-state recovery must dispatch its snapshot mutations so repository
	// state (archive, pin, and mute) catches up with the recovered WhatsApp state.
	client.EmitAppStateEventsOnFullSync = true

	w := &WhatsAppClient{
		client:                  client,
		logLevel:                logLevel,
		dbURL:                   dbURL,
		dbLog:                   dbLog,
		container:               container,
		appStateRecoveryWaiters: make(map[appstate.WAPatchName][]chan struct{}),
	}
	// meowcaller wraps the same whatsmeow.Client and MUST be created before
	// whatsmeow.Connect() so call hooks are attached before the receive loop starts.
	w.callClient = meowcaller.NewClient(client)

	return w, nil
}

func (w *WhatsAppClient) SetLogger(logger MessageLogger) {
	w.logger = logger
}

func (w *WhatsAppClient) log(msgID string, to string, content string, msgType string, mediaURL string, isAutomatic bool, replyToID string) {
	if w.logger != nil {
		w.logger.LogSentMessage(msgID, to, "me", to, content, msgType, mediaURL, isAutomatic, replyToID)
	}
}

func (w *WhatsAppClient) logWithMentions(msgID, to, content, msgType, mediaURL string, isAutomatic bool, replyToID string, mentions []string) {
	if logger, ok := w.logger.(MentionMessageLogger); ok {
		logger.LogSentMessageWithMentions(msgID, to, "me", to, content, msgType, mediaURL, isAutomatic, replyToID, mentions)
		return
	}
	w.log(msgID, to, content, msgType, mediaURL, isAutomatic, replyToID)
}

func (w *WhatsAppClient) SendMessage(ctx context.Context, to string, text string, isAutomatic bool) (string, error) {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		Conversation: proto.String(text),
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), text, "text", "", isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

// SendMessageWithPreview sends a text message; when the text contains an
// http(s) URL it attaches a scraped link preview, mirroring the official
// clients. Falls back to a plain message when scraping fails.
func (w *WhatsAppClient) SendMessageWithPreview(ctx context.Context, to string, text string, isAutomatic bool) (string, error) {
	return w.SendMessageWithPreviewAndMentions(ctx, to, text, isAutomatic, nil)
}

// SendMessageWithPreviewAndMentions sends text with optional WhatsApp mention
// metadata while preserving the link-preview behavior of SendMessageWithPreview.
func (w *WhatsAppClient) SendMessageWithPreviewAndMentions(ctx context.Context, to, text string, isAutomatic bool, mentions []string) (string, error) {
	return w.SendText(ctx, to, text, isAutomatic, mentions, false)
}

// SendText sends text with optional mentions. Unless noPreview is set, the
// first URL in the text is scraped and attached as a link preview card;
// scraping failures fall back to plain text.
func (w *WhatsAppClient) SendText(ctx context.Context, to, text string, isAutomatic bool, mentions []string, noPreview bool) (string, error) {
	mentions = normalizeMentionJIDs(mentions)
	var preview *LinkPreview
	if rawURL := FirstURLInText(text); rawURL != "" && !noPreview {
		preview = ScrapeLinkPreview(ctx, rawURL)
	}
	if preview == nil && len(mentions) == 0 {
		return w.SendMessage(ctx, to, text, isAutomatic)
	}

	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}
	et := &waProto.ExtendedTextMessage{
		Text: proto.String(text),
	}
	if preview != nil {
		et.MatchedText = proto.String(preview.URL)
		et.Title = proto.String(preview.Title)
		et.Description = proto.String(preview.Description)
	}
	if len(mentions) > 0 {
		et.ContextInfo = &waProto.ContextInfo{MentionedJID: mentions}
	}
	if preview != nil && len(preview.JPEGThumbnail) > 0 {
		et.JPEGThumbnail = preview.JPEGThumbnail
	}
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{ExtendedTextMessage: et})
	if err != nil {
		return "", err
	}
	if logger, ok := w.logger.(LinkPreviewMessageLogger); ok && preview != nil {
		logger.LogSentMessageWithPreview(resp.ID, targetJID.String(), "me", targetJID.String(), text, "text", "", isAutomatic, "", mentions, preview)
	} else {
		w.logWithMentions(resp.ID, targetJID.String(), text, "text", "", isAutomatic, "", mentions)
	}
	return resp.ID, nil
}

// sendMessage is whatsmeow's SendMessage plus the chat's disappearing timer
// on every message that can carry one. A post to a community goes to its
// announcement group.
func (w *WhatsAppClient) sendMessage(ctx context.Context, to waTypes.JID, msg *waProto.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	to = w.postTarget(to)
	if lookup, ok := w.logger.(DisappearingLookup); ok {
		if secs := lookup.ChatDisappearingSecs(to.ToNonAD().String()); secs > 0 {
			stampExpiration(msg, secs)
		}
	}
	if w.groupKind(to).IsAnnouncement {
		stampSecret(msg)
	}
	return w.client.SendMessage(ctx, to, msg, extra...)
}

// stampExpiration sets ContextInfo.Expiration on the message's payload. A
// plain conversation is promoted to an extended text message to carry it.
func stampExpiration(msg *waProto.Message, secs uint32) {
	if msg == nil {
		return
	}
	set := func(ci **waProto.ContextInfo) {
		if *ci == nil {
			*ci = &waProto.ContextInfo{}
		}
		(*ci).Expiration = proto.Uint32(secs)
	}
	switch {
	case msg.Conversation != nil:
		msg.ExtendedTextMessage = &waProto.ExtendedTextMessage{Text: msg.Conversation}
		msg.Conversation = nil
		set(&msg.ExtendedTextMessage.ContextInfo)
	case msg.ExtendedTextMessage != nil:
		set(&msg.ExtendedTextMessage.ContextInfo)
	case msg.ImageMessage != nil:
		set(&msg.ImageMessage.ContextInfo)
	case msg.VideoMessage != nil:
		set(&msg.VideoMessage.ContextInfo)
	case msg.AudioMessage != nil:
		set(&msg.AudioMessage.ContextInfo)
	case msg.DocumentMessage != nil:
		set(&msg.DocumentMessage.ContextInfo)
	case msg.StickerMessage != nil:
		set(&msg.StickerMessage.ContextInfo)
	case msg.LocationMessage != nil:
		set(&msg.LocationMessage.ContextInfo)
	case msg.LiveLocationMessage != nil:
		set(&msg.LiveLocationMessage.ContextInfo)
	case msg.ContactMessage != nil:
		set(&msg.ContactMessage.ContextInfo)
	case msg.ContactsArrayMessage != nil:
		set(&msg.ContactsArrayMessage.ContextInfo)
	case msg.PollCreationMessage != nil:
		set(&msg.PollCreationMessage.ContextInfo)
	case msg.PollCreationMessageV2 != nil:
		set(&msg.PollCreationMessageV2.ContextInfo)
	case msg.PollCreationMessageV3 != nil:
		set(&msg.PollCreationMessageV3.ContextInfo)
	case msg.InteractiveMessage != nil:
		set(&msg.InteractiveMessage.ContextInfo)
	case msg.AlbumMessage != nil:
		set(&msg.AlbumMessage.ContextInfo)
	}
}

func normalizeMentionJIDs(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		jid, err := waTypes.ParseJID(strings.TrimSpace(value))
		if err != nil || jid.IsEmpty() || jid.Server == waTypes.GroupServer || jid.Server == waTypes.BroadcastServer {
			continue
		}
		jid = jid.ToNonAD()
		if _, exists := seen[jid.String()]; exists {
			continue
		}
		seen[jid.String()] = struct{}{}
		result = append(result, jid.String())
	}
	return result
}

func (w *WhatsAppClient) SendMessageToJID(ctx context.Context, to waTypes.JID, text string, isAutomatic bool) (string, error) {
	resp, sendErr := w.sendMessage(ctx, to, &waProto.Message{
		Conversation: proto.String(text),
	})
	if sendErr == nil {
		w.log(resp.ID, to.String(), text, "text", "", isAutomatic, "")
		return resp.ID, nil
	}
	return "", sendErr
}

func (w *WhatsAppClient) SendImage(ctx context.Context, to string, data []byte, caption string, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return "", err
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		ImageMessage: &waProto.ImageMessage{
			Caption:       proto.String(caption),
			Mimetype:      proto.String("image/jpeg"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
		},
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), caption, "image", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) SendVideo(ctx context.Context, to string, data []byte, caption string, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaVideo)
	if err != nil {
		return "", err
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		VideoMessage: &waProto.VideoMessage{
			Caption:       proto.String(caption),
			Mimetype:      proto.String("video/mp4"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
		},
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), caption, "video", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) SendDocument(ctx context.Context, to string, data []byte, title string, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaDocument)
	if err != nil {
		return "", err
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	mimetype := http.DetectContentType(data)

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		DocumentMessage: &waProto.DocumentMessage{
			Title:         proto.String(title),
			Mimetype:      proto.String(mimetype),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
			FileName:      proto.String(title),
		},
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), title, "document", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) SendSticker(ctx context.Context, to string, data []byte, isAnimated bool, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return "", err
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		StickerMessage: &waProto.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
			IsAnimated:    proto.Bool(isAnimated),
		},
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), "[Sticker]", "sticker", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

// SendAudioSticker uploads both the WebP sticker and its attached audio clip,
// then sends them as a WhatsApp AudioStickerMessage (StickerMessage with
// embedded AudioMessage).
func (w *WhatsAppClient) SendAudioSticker(ctx context.Context, to string, stickerData []byte, isAnimated bool, mediaURL string, audioData []byte, audioMime string, audioSeconds uint32, audioURL string, isAutomatic bool) (string, error) {
	uploadedSticker, err := w.client.Upload(ctx, stickerData, whatsmeow.MediaImage)
	if err != nil {
		return "", fmt.Errorf("upload sticker: %w", err)
	}
	uploadedAudio, err := w.client.Upload(ctx, audioData, whatsmeow.MediaAudio)
	if err != nil {
		return "", fmt.Errorf("upload sticker audio: %w", err)
	}
	if audioMime == "" {
		audioMime = "audio/ogg; codecs=opus"
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	stickerMsg := &waProto.StickerMessage{
		Mimetype:      proto.String("image/webp"),
		URL:           proto.String(uploadedSticker.URL),
		DirectPath:    proto.String(uploadedSticker.DirectPath),
		MediaKey:      uploadedSticker.MediaKey,
		FileEncSHA256: uploadedSticker.FileEncSHA256,
		FileSHA256:    uploadedSticker.FileSHA256,
		FileLength:    proto.Uint64(uploadedSticker.FileLength),
		IsAnimated:    proto.Bool(isAnimated),
		Audio: &waProto.StickerMessage_AudioMessage{
			AudioMessage: &waProto.AudioMessage{
				Mimetype:      proto.String(audioMime),
				URL:           proto.String(uploadedAudio.URL),
				DirectPath:    proto.String(uploadedAudio.DirectPath),
				MediaKey:      uploadedAudio.MediaKey,
				FileEncSHA256: uploadedAudio.FileEncSHA256,
				FileSHA256:    uploadedAudio.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(audioData))),
				Seconds:       proto.Uint32(audioSeconds),
			},
		},
	}

	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		AudioStickerMessage: &waProto.FutureProofMessage{
			Message: &waProto.Message{
				StickerMessage: stickerMsg,
			},
		},
	})
	if err == nil {
		w.log(resp.ID, targetJID.String(), "[Sticker]", "sticker", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

// DownloadAudioMessage downloads and decrypts an embedded AudioMessage (for
// example, the audio track attached to a sound sticker).
func (w *WhatsAppClient) DownloadAudioMessage(ctx context.Context, audio *waProto.AudioMessage) ([]byte, error) {
	if audio == nil {
		return nil, fmt.Errorf("no audio message provided")
	}
	data, err := w.client.Download(ctx, audio)
	if err != nil {
		return nil, fmt.Errorf("download audio failed: %w", err)
	}
	return data, nil
}

func (w *WhatsAppClient) SendDocumentToJID(ctx context.Context, to waTypes.JID, data []byte, title string, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaDocument)
	if err != nil {
		return "", err
	}

	mimetype := http.DetectContentType(data)

	resp, err := w.sendMessage(ctx, to, &waProto.Message{
		DocumentMessage: &waProto.DocumentMessage{
			Title:         proto.String(title),
			Mimetype:      proto.String(mimetype),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
			FileName:      proto.String(title),
		},
	})
	if err == nil {
		w.log(resp.ID, to.String(), title, "document", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) SendAudio(ctx context.Context, to string, data []byte, mimetype string, ptt bool, seconds uint32, waveform []byte, mediaURL string) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaAudio)
	if err != nil {
		return "", err
	}

	targetJID, _ := waTypes.ParseJID(to)
	if targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}

	return w.SendAudioToJID(ctx, targetJID, data, uploaded, mimetype, ptt, seconds, waveform, mediaURL)
}

func (w *WhatsAppClient) SendAudioToJID(ctx context.Context, to waTypes.JID, data []byte, uploaded whatsmeow.UploadResponse, mimetype string, ptt bool, seconds uint32, waveform []byte, mediaURL string) (string, error) {
	resp, err := w.sendMessage(ctx, to, &waProto.Message{
		AudioMessage: &waProto.AudioMessage{
			Mimetype:      proto.String(mimetype),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uint64(len(data))),
			Seconds:       proto.Uint32(seconds),
			PTT:           proto.Bool(ptt),
			Waveform:      waveform,
		},
	})
	if err == nil {
		msgType := "audio"
		if ptt {
			msgType = "ptt"
		}
		content := "[Audio]"
		if ptt {
			content = "[Voice Message]"
		}
		w.log(resp.ID, to.String(), content, msgType, mediaURL, false, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) SendStickerToJID(ctx context.Context, to waTypes.JID, data []byte, isAnimated bool, mediaURL string, isAutomatic bool) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaImage)
	if err != nil {
		return "", err
	}

	resp, err := w.sendMessage(ctx, to, &waProto.Message{
		StickerMessage: &waProto.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
			IsAnimated:    proto.Bool(isAnimated),
		},
	})
	if err == nil {
		w.log(resp.ID, to.String(), "[Sticker]", "sticker", mediaURL, isAutomatic, "")
		return resp.ID, nil
	}
	return "", err
}

func (w *WhatsAppClient) DeleteMessage(ctx context.Context, to string, msgID string) error {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		return err
	}
	targetJID = w.postTarget(targetJID)
	senderJID := w.client.Store.ID.ToNonAD()
	_, err = w.sendMessage(ctx, targetJID, w.client.BuildRevoke(targetJID, senderJID, msgID))
	return err
}

func (w *WhatsAppClient) EditMessage(ctx context.Context, to string, msgID string, newText string) error {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		return err
	}
	targetJID = w.postTarget(targetJID)
	_, err = w.sendMessage(ctx, targetJID, w.client.BuildEdit(targetJID, msgID, &waProto.Message{
		Conversation: proto.String(newText),
	}))
	return err
}

func (w *WhatsAppClient) ReplyMessage(ctx context.Context, to string, msgID string, text string) error {
	return w.ReplyMessageWithMentions(ctx, to, msgID, "", text, nil)
}

func (w *WhatsAppClient) ReplyMessageWithMentions(ctx context.Context, to, msgID, participant, text string, mentions []string) error {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		return err
	}

	targetJID = w.postTarget(targetJID)
	if kind := w.groupKind(targetJID); kind.IsAnnouncement && kind.ReadOnly {
		// Members cannot post announcements, but they can comment on them.
		_, err := w.SendComment(ctx, targetJID.String(), msgID, participant, text, mentions, false)
		return err
	}

	mentions = normalizeMentionJIDs(mentions)
	contextInfo := &waProto.ContextInfo{
		StanzaID:     proto.String(msgID),
		MentionedJID: mentions,
	}
	if targetJID.Server == waTypes.GroupServer {
		if participant == "me" || participant == "" {
			if ownJID := w.client.Store.ID; ownJID != nil {
				participant = ownJID.ToNonAD().String()
			}
		}
		if parsed, parseErr := waTypes.ParseJID(participant); parseErr == nil && !parsed.IsEmpty() {
			contextInfo.Participant = proto.String(parsed.ToNonAD().String())
		}
	}
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		ExtendedTextMessage: &waProto.ExtendedTextMessage{
			Text:        proto.String(text),
			ContextInfo: contextInfo,
		},
	})
	if err == nil {
		w.logWithMentions(resp.ID, targetJID.String(), text, "text", "", false, msgID, mentions)
	}
	return err
}

func (w *WhatsAppClient) DownloadMedia(ctx context.Context, msg *chatmodel.IncomingMessage) ([]byte, bool, error) {
	var downloadableMedia whatsmeow.DownloadableMessage
	var isAnimated bool

	vmsg := msg.VMessage
	if inner := vmsg.GetAudioStickerMessage().GetMessage(); inner != nil {
		vmsg = inner
	}

	if vmsg.GetVideoMessage() != nil {
		downloadableMedia = vmsg.GetVideoMessage()
		isAnimated = true
	} else if vmsg.GetImageMessage() != nil {
		downloadableMedia = vmsg.GetImageMessage()
		isAnimated = false
	} else if vmsg.GetStickerMessage() != nil {
		downloadableMedia = vmsg.GetStickerMessage()
		isAnimated = vmsg.GetStickerMessage().GetIsAnimated()
	} else if vmsg.GetDocumentMessage() != nil {
		downloadableMedia = vmsg.GetDocumentMessage()
		isAnimated = false
	} else if vmsg.GetAudioMessage() != nil {
		downloadableMedia = vmsg.GetAudioMessage()
		isAnimated = false
	}

	if downloadableMedia == nil {
		return nil, isAnimated, fmt.Errorf("no downloadable media found")
	}

	data, err := w.client.Download(ctx, downloadableMedia)
	if err != nil {
		return nil, isAnimated, fmt.Errorf("download failed: %w", err)
	}

	return data, isAnimated, nil
}

func (w *WhatsAppClient) GetUserInfo(ctx context.Context, jid string) (*contactmodel.UserInfo, error) {
	targetJID, err := waTypes.ParseJID(jid)
	if err != nil {
		targetJID = waTypes.NewJID(jid, waTypes.DefaultUserServer)
	}
	userInfo, err := w.client.GetUserInfo(ctx, []waTypes.JID{targetJID})
	if err != nil {
		return nil, err
	}

	if len(userInfo) == 0 {
		return &contactmodel.UserInfo{JID: targetJID.String()}, nil
	}

	for _, info := range userInfo {
		return &contactmodel.UserInfo{
			JID: targetJID.String(),
			LID: info.LID.String(),
		}, nil
	}

	return &contactmodel.UserInfo{JID: targetJID.String()}, nil
}

func (w *WhatsAppClient) GetGroupInfo(ctx context.Context, jid string) (*groupmodel.Group, error) {
	targetJID, _ := waTypes.ParseJID(jid)
	groupInfo, err := w.client.GetGroupInfo(ctx, targetJID)
	if err != nil {
		return nil, err
	}
	participants := make([]*groupmodel.Participant, len(groupInfo.Participants))
	for i, p := range groupInfo.Participants {
		participants[i] = &groupmodel.Participant{
			JID: p.JID.String(),
			LID: p.JID.String(),
		}
	}

	return &groupmodel.Group{
		JID:          groupInfo.JID.String(),
		Name:         groupInfo.Name,
		Participants: participants,
	}, nil
}

func (w *WhatsAppClient) GetJoinedGroups() ([]*waTypes.GroupInfo, error) {
	return w.client.GetJoinedGroups(context.Background())
}

func (w *WhatsAppClient) GetGroupParticipants(groupJID waTypes.JID) ([]waTypes.GroupParticipant, error) {
	info, err := w.client.GetGroupInfo(context.Background(), groupJID)
	if err != nil {
		return nil, err
	}
	return info.Participants, nil
}

func (w *WhatsAppClient) Connect() error {
	if err := w.client.Connect(); err != nil {
		return err
	}
	w.startWakeWatchdog()
	return nil
}

func (w *WhatsAppClient) Disconnect() {
	w.stopWakeWatchdog()
	w.client.Disconnect()
}

// startWakeWatchdog detects OS suspend/resume via a jump between wall clock
// and monotonic clock, and forces an immediate reconnect so half-open TCP
// sockets do not hang for minutes waiting on keepalive timeouts.
func (w *WhatsAppClient) startWakeWatchdog() {
	w.watchdogMu.Lock()
	if w.watchdogStop != nil {
		w.watchdogStop()
	}
	ctx, stop := context.WithCancel(context.Background())
	w.watchdogStop = stop
	client := w.client
	w.watchdogMu.Unlock()

	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		lastWall := time.Now().Round(0)
		lastMono := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				wallDelta := now.Round(0).Sub(lastWall)
				monoDelta := now.Sub(lastMono)
				lastWall = now.Round(0)
				lastMono = now
				if wallJump := wallDelta - monoDelta; wallJump > 20*time.Second {
					if client == nil || client.Store == nil || client.Store.ID == nil {
						continue
					}
					fmt.Printf("[WATCHDOG] System wake detected (clock jumped %v), reconnecting WhatsApp...\n", wallJump.Round(time.Second))
					client.Disconnect()
					retryWakeConnect(ctx, client.ConnectContext, 500*time.Millisecond)
					lastWall = time.Now().Round(0)
					lastMono = time.Now()
				}
			}
		}
	}()
}

// Keep the connection context alive until the session is stopped.
// RetryWakeConnect retries WhatsApp reconnection after system wake with capped backoff.
func RetryWakeConnect(ctx context.Context, connect func(context.Context) error, delay time.Duration) {
	retryWakeConnect(ctx, connect, delay)
}

func retryWakeConnect(ctx context.Context, connect func(context.Context) error, delay time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if ctx.Err() != nil {
			return
		}
		err := connect(ctx)
		if err == nil || errors.Is(err, whatsmeow.ErrAlreadyConnected) || errors.Is(err, waStore.ErrDeviceDeleted) || ctx.Err() != nil {
			return
		}
		delay = min(2*delay, 30*time.Second)
		fmt.Printf("[WATCHDOG] Reconnect failed: %v, retrying in %v\n", err, delay)
	}
}

func (w *WhatsAppClient) stopWakeWatchdog() {
	w.watchdogMu.Lock()
	if w.watchdogStop != nil {
		w.watchdogStop()
		w.watchdogStop = nil
	}
	w.watchdogMu.Unlock()
}

func (w *WhatsAppClient) Logout() error {
	err := w.client.Logout(context.Background())
	if err == nil {
		w.stopWakeWatchdog()
	}
	return err
}

func (w *WhatsAppClient) GetClient() interface{} {
	return w.client
}

// CoreClient exposes the typed client for history parsing and peer requests.
func (w *WhatsAppClient) CoreClient() *whatsmeow.Client { return w.client }

func (w *WhatsAppClient) SetChatPinned(ctx context.Context, jid waTypes.JID, pinned bool) error {
	return w.sendAppStatePatch(ctx, appstate.BuildPin(jid, pinned))
}

func (w *WhatsAppClient) SetChatArchived(ctx context.Context, jid waTypes.JID, archived bool, lastMessageTimestamp time.Time, lastMessageKey *waCommon.MessageKey) error {
	return w.sendAppStatePatch(ctx, appstate.BuildArchive(jid, archived, lastMessageTimestamp, lastMessageKey))
}

func (w *WhatsAppClient) SetChatMuted(ctx context.Context, jid waTypes.JID, muted bool, duration time.Duration) error {
	return w.sendAppStatePatch(ctx, appstate.BuildMute(jid, muted, duration))
}

// SetMessageStarred syncs a star to the phone. The app-state index carries the
// sender only for other people's messages in groups; everywhere else it is "0".
func (w *WhatsAppClient) SetMessageStarred(ctx context.Context, chat waTypes.JID, participant string, msgID string, fromMe, starred bool) error {
	sender := chat
	if !fromMe && chat.Server == waTypes.GroupServer {
		if parsed, err := waTypes.ParseJID(participant); err == nil && !parsed.IsEmpty() {
			sender = parsed.ToNonAD()
		}
	}
	return w.sendAppStatePatch(ctx, appstate.BuildStar(chat, sender, msgID, fromMe, starred))
}

// PinInChat pins or unpins a message for everyone in the chat. durationSecs
// is the pin lifetime (86400, 604800 or 2592000) and is ignored when unpinning.
func (w *WhatsAppClient) PinInChat(ctx context.Context, chat waTypes.JID, participant string, msgID string, fromMe, pin bool, durationSecs uint32) error {
	key := &waCommon.MessageKey{
		RemoteJID: proto.String(chat.String()),
		FromMe:    proto.Bool(fromMe),
		ID:        proto.String(msgID),
	}
	if !fromMe && chat.Server == waTypes.GroupServer {
		if parsed, err := waTypes.ParseJID(participant); err == nil && !parsed.IsEmpty() {
			key.Participant = proto.String(parsed.ToNonAD().String())
		}
	}
	msg := &waProto.Message{
		PinInChatMessage: &waProto.PinInChatMessage{
			Key:               key,
			Type:              waProto.PinInChatMessage_UNPIN_FOR_ALL.Enum(),
			SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
		},
		MessageContextInfo: &waProto.MessageContextInfo{
			MessageAddOnDurationInSecs: proto.Uint32(0),
			MessageAddOnExpiryType:     waProto.MessageContextInfo_STATIC.Enum(),
		},
	}
	if pin {
		msg.PinInChatMessage.Type = waProto.PinInChatMessage_PIN_FOR_ALL.Enum()
		msg.MessageContextInfo.MessageAddOnDurationInSecs = proto.Uint32(durationSecs)
	}
	_, err := w.client.SendMessage(ctx, chat, msg)
	return err
}

// SetDisappearingTimer changes the chat's disappearing-messages timer.
func (w *WhatsAppClient) SetDisappearingTimer(ctx context.Context, chat waTypes.JID, timer time.Duration) error {
	return w.client.SetDisappearingTimer(ctx, chat, timer, time.Time{})
}

// ReplyToStatus answers a status (story) in a one-to-one chat with its poster,
// quoting the status the way the official clients do.
func (w *WhatsAppClient) ReplyToStatus(ctx context.Context, poster waTypes.JID, statusID, text string, quoted *waProto.Message) (string, error) {
	poster = poster.ToNonAD()
	resp, err := w.sendMessage(ctx, poster, &waProto.Message{
		ExtendedTextMessage: &waProto.ExtendedTextMessage{
			Text: proto.String(text),
			ContextInfo: &waProto.ContextInfo{
				StanzaID:      proto.String(statusID),
				Participant:   proto.String(poster.String()),
				RemoteJID:     proto.String(waTypes.StatusBroadcastJID.String()),
				QuotedMessage: quoted,
			},
		},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// sendAppStatePatch retries once after a normal app-state sync. If that sync
// cannot reconcile a known LTHash mismatch, it asks the primary device for a
// recovery snapshot and retries after whatsmeow has applied that snapshot.
func (w *WhatsAppClient) sendAppStatePatch(ctx context.Context, patch appstate.PatchInfo) error {
	w.appStateMutationMu.Lock()
	defer w.appStateMutationMu.Unlock()

	err := w.client.SendAppState(ctx, patch)
	if err == nil || !errors.Is(err, appstate.ErrMismatchingLTHash) {
		return err
	}

	firstErr := err
	fullSyncErr := w.client.FetchAppState(ctx, patch.Type, true, false)
	if fullSyncErr == nil {
		err = w.client.SendAppState(ctx, patch)
		if err == nil || !errors.Is(err, appstate.ErrMismatchingLTHash) {
			return err
		}
		firstErr = err
	}

	if err = w.requestAppStateRecovery(ctx, patch.Type); err != nil {
		if fullSyncErr != nil {
			return fmt.Errorf("app state %s is out of sync (full sync failed: %v; recovery failed: %w)", patch.Type, fullSyncErr, err)
		}
		return fmt.Errorf("app state %s is out of sync after full sync (%v); recovery failed: %w", patch.Type, firstErr, err)
	}

	if err = w.client.SendAppState(ctx, patch); err != nil {
		return fmt.Errorf("app state %s recovery completed, but retry failed: %w", patch.Type, err)
	}
	return nil
}

func (w *WhatsAppClient) requestAppStateRecovery(ctx context.Context, name appstate.WAPatchName) error {
	waiter := make(chan struct{})
	w.appStateRecoveryMu.Lock()
	w.appStateRecoveryWaiters[name] = append(w.appStateRecoveryWaiters[name], waiter)
	w.appStateRecoveryMu.Unlock()
	defer w.removeAppStateRecoveryWaiter(name, waiter)

	if _, err := w.client.SendPeerMessage(ctx, whatsmeow.BuildAppStateRecoveryRequest(name)); err != nil {
		return fmt.Errorf("send recovery request: %w", err)
	}

	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-waiter:
		return nil
	case <-timer.C:
		return fmt.Errorf("timed out waiting for the primary device to recover %s", name)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *WhatsAppClient) removeAppStateRecoveryWaiter(name appstate.WAPatchName, waiter chan struct{}) {
	w.appStateRecoveryMu.Lock()
	defer w.appStateRecoveryMu.Unlock()
	waiters := w.appStateRecoveryWaiters[name]
	for i, current := range waiters {
		if current == waiter {
			waiters = append(waiters[:i], waiters[i+1:]...)
			break
		}
	}
	if len(waiters) == 0 {
		delete(w.appStateRecoveryWaiters, name)
	} else {
		w.appStateRecoveryWaiters[name] = waiters
	}
}

func (w *WhatsAppClient) notifyAppStateRecoveryComplete(name appstate.WAPatchName) {
	w.appStateRecoveryMu.Lock()
	waiters := w.appStateRecoveryWaiters[name]
	delete(w.appStateRecoveryWaiters, name)
	w.appStateRecoveryMu.Unlock()
	for _, waiter := range waiters {
		close(waiter)
	}
}

// GetCallClient returns the meowcaller.Client wrapping the same whatsmeow.Client.
// It is non-nil as soon as the WhatsAppClient is constructed (before Connect).
func (w *WhatsAppClient) GetCallClient() *meowcaller.Client {
	return w.callClient
}

func (w *WhatsAppClient) AddEventHandler(handler func(event interface{})) {
	wrapped := func(event interface{}) {
		if complete, ok := event.(*events.AppStateSyncComplete); ok && complete.Recovery {
			w.notifyAppStateRecoveryComplete(complete.Name)
		}
		handler(event)
	}
	w.handlersMu.Lock()
	w.handlers = append(w.handlers, wrapped)
	w.handlersMu.Unlock()
	w.client.AddEventHandler(wrapped)
}

// Phone returns the phone number (JID user part) of the paired account, or ""
// when nobody is logged in.
func (w *WhatsAppClient) Phone() string {
	if w.client == nil || w.client.Store == nil || w.client.Store.ID == nil {
		return ""
	}
	return w.client.Store.ID.User
}

// ResetSession replaces the underlying whatsmeow client with one on a brand new
// (unpaired) device, so a different account can be linked without restarting
// the process. The WhatsAppClient pointer, registered event handlers and the
// call client wiring stay valid. Call it after Logout / events.LoggedOut.
func (w *WhatsAppClient) ResetSession() {
	w.stopWakeWatchdog()
	refreshWAVersion()
	old := w.client
	if old != nil {
		old.Disconnect()
	}
	client := whatsmeow.NewClient(w.container.NewDevice(), waLog.Stdout("Client", w.logLevel, true))
	client.ManualHistorySyncDownload = true
	client.EmitAppStateEventsOnFullSync = true
	w.callClient = meowcaller.NewClient(client)
	w.client = client

	w.handlersMu.Lock()
	for _, h := range w.handlers {
		client.AddEventHandler(h)
	}
	w.handlersMu.Unlock()
}

func (w *WhatsAppClient) GetQRChannel(ctx context.Context) (<-chan QREvent, error) {
	qrChan, err := w.client.GetQRChannel(ctx)
	if err != nil {
		return nil, err
	}

	resultChan := make(chan QREvent)
	go func() {
		for evt := range qrChan {
			resultChan <- QREvent{
				Event: evt.Event,
				Code:  evt.Code,
			}
		}
		close(resultChan)
	}()

	return resultChan, nil
}

func (w *WhatsAppClient) IsLoggedIn() bool {
	return w.client.Store.ID != nil
}

// IsConnected reports whether the underlying whatsmeow websocket is actively
// connected. Unlike IsLoggedIn (which only checks a stored device), this is true
// only while the connection is live.
func (w *WhatsAppClient) IsConnected() bool {
	return w.client != nil && w.client.IsConnected()
}

func (w *WhatsAppClient) GetProfilePictureInfo(ctx context.Context, jid string) (string, error) {
	targetJID, err := waTypes.ParseJID(jid)
	if err != nil {
		return "", err
	}

	var params *whatsmeow.GetProfilePictureParams
	if w.groupKind(targetJID).IsCommunity {
		params = &whatsmeow.GetProfilePictureParams{IsCommunity: true}
	}
	info, err := w.client.GetProfilePictureInfo(ctx, targetJID, params)
	if err != nil {
		return "", err
	}

	if info == nil {
		return "", fmt.Errorf("no profile picture found")
	}

	if info.URL != "" {
		return info.URL, nil
	}

	return "", fmt.Errorf("no profile picture URL found")
}

// ReadTarget pairs a message ID with its sender (used to group group-chat
// read receipts per participant).
type ReadTarget struct {
	ID     string
	Sender string
}

// SendReadReceipts sends WhatsApp read receipts for the given messages. In
// groups one receipt is sent per distinct sender (as WhatsApp requires).
func (w *WhatsAppClient) SendReadReceipts(ctx context.Context, chatID string, targets []ReadTarget) error {
	if len(targets) == 0 {
		return nil
	}
	chatJID, err := waTypes.ParseJID(chatID)
	if err != nil {
		return err
	}
	now := time.Now()

	if chatJID.Server != waTypes.GroupServer {
		ids := make([]waTypes.MessageID, 0, len(targets))
		for _, t := range targets {
			ids = append(ids, t.ID)
		}
		return w.client.MarkRead(ctx, ids, now, chatJID, chatJID)
	}

	bySender := map[waTypes.JID][]waTypes.MessageID{}
	for _, t := range targets {
		sender := waTypes.EmptyJID
		if parsed, perr := waTypes.ParseJID(t.Sender); perr == nil {
			sender = parsed.ToNonAD()
		}
		bySender[sender] = append(bySender[sender], t.ID)
	}
	for sender, ids := range bySender {
		if sender.IsEmpty() {
			continue
		}
		if err := w.client.MarkRead(ctx, ids, now, chatJID, sender); err != nil {
			return err
		}
	}
	return nil
}

// SubscribeUserPresence subscribes to a user's availability updates. Presence
// events only flow after this; WhatsApp requires re-subscribing per chat.
func (w *WhatsAppClient) SubscribeUserPresence(ctx context.Context, jid string) error {
	targetJID, err := waTypes.ParseJID(jid)
	if err != nil {
		return err
	}
	w.markOnlineWhileWatching(ctx)
	if targetJID.Server == waTypes.GroupServer {
		// Groups have no availability to subscribe to; being online is enough
		// for their typing events to arrive.
		return nil
	}
	return w.client.SubscribePresence(ctx, targetJID)
}

// presenceIdleAfter is how long the account stays online after the last chat
// was opened. Clients renew it while a chat stays open.
const presenceIdleAfter = 5 * time.Minute

// markOnlineWhileWatching sets the account online, which WhatsApp requires
// before it sends "typing..." events, and schedules going offline again.
// Staying online for good would stop push notifications on the phone.
func (w *WhatsAppClient) markOnlineWhileWatching(ctx context.Context) {
	w.presenceMu.Lock()
	defer w.presenceMu.Unlock()
	if err := w.client.SendPresence(ctx, waTypes.PresenceAvailable); err != nil {
		fmt.Printf("[PRESENCE] Couldn't go online: %v\n", err)
	}
	if w.presenceIdle != nil {
		w.presenceIdle.Stop()
	}
	w.presenceIdle = time.AfterFunc(presenceIdleAfter, func() {
		if err := w.client.SendPresence(context.Background(), waTypes.PresenceUnavailable); err != nil {
			fmt.Printf("[PRESENCE] Couldn't go offline: %v\n", err)
		}
	})
}

func (w *WhatsAppClient) SendPresence(to string, isTyping bool) error {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		return err
	}

	presence := waTypes.ChatPresencePaused
	if isTyping {
		presence = waTypes.ChatPresenceComposing
	}

	return w.client.SendChatPresence(context.Background(), targetJID, presence, waTypes.ChatPresenceMediaText)
}

// SendReaction sends an emoji reaction to a specific message. An empty emoji
// removes the reaction. authorJID is the sender of the reacted-to message
// (empty for own messages).
func (w *WhatsAppClient) SendReaction(ctx context.Context, to, msgID, emoji, authorJID string) error {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil {
		return err
	}
	targetJID = w.postTarget(targetJID)
	if w.groupKind(targetJID).IsAnnouncement {
		return w.sendAnnouncementReaction(ctx, targetJID, msgID, emoji, authorJID)
	}
	author := waTypes.EmptyJID
	if authorJID != "" && authorJID != "me" {
		if parsed, perr := waTypes.ParseJID(authorJID); perr == nil {
			author = parsed.ToNonAD()
		}
	}
	_, err = w.sendMessage(ctx, targetJID, w.client.BuildReaction(targetJID, author, msgID, emoji))
	return err
}

// SendPoll sends a poll. selectableCount <= 0 means single choice; pass
// len(options) for a multi-select poll.
func (w *WhatsAppClient) SendPoll(ctx context.Context, to, question string, options []string, selectableCount int) (string, error) {
	if selectableCount <= 0 || selectableCount > len(options) {
		selectableCount = 1
	}
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, w.client.BuildPollCreation(question, options, selectableCount))
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// QuickReplyButton represents a single quick_reply button inside an
// InteractiveMessage (NativeFlowMessage).
type QuickReplyButton struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// CTAButton represents a cta_url or cta_copy button inside a NativeFlowMessage.
type CTAButton struct {
	Type     string `json:"type"` // "cta_url" | "cta_copy"
	Text     string `json:"text"`
	URL      string `json:"url,omitempty"`
	CopyCode string `json:"copyCode,omitempty"`
}

// InteractiveRowInput represents one row in a single_select list section.
type InteractiveRowInput struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// InteractiveSectionInput represents one section in a single_select list.
type InteractiveSectionInput struct {
	Title string                `json:"title,omitempty"`
	Rows  []InteractiveRowInput `json:"rows"`
}

// InteractiveCardButtonInput represents a button on a carousel card.
type InteractiveCardButtonInput struct {
	Type     string `json:"type"` // "quick_reply" | "cta_url" | "cta_copy"
	ID       string `json:"id,omitempty"`
	Text     string `json:"text"`
	URL      string `json:"url,omitempty"`
	CopyCode string `json:"copyCode,omitempty"`
}

// InteractiveCardInput represents one card in a CarouselMessage.
type InteractiveCardInput struct {
	Title     string                       `json:"title,omitempty"`
	Body      string                       `json:"body,omitempty"`
	Footer    string                       `json:"footer,omitempty"`
	MediaType string                       `json:"mediaType,omitempty"` // "image" | "video"
	MediaData []byte                       `json:"-"`
	MediaURL  string                       `json:"mediaUrl,omitempty"`
	Buttons   []InteractiveCardButtonInput `json:"buttons"`
}

// AlbumMediaInput represents one image or video item in an AlbumMessage.
type AlbumMediaInput struct {
	MediaType string // "image" | "video"
	Data      []byte
	MediaURL  string
	Caption   string
}

// AlbumItemResult describes one sent child media item of an album.
type AlbumItemResult struct {
	MsgID     string
	MediaURL  string
	MediaType string
	Caption   string
}

// sendInteractiveMessage wraps an InteractiveMessage with the <biz> interactive
// XMPP node and sends it via w.sendMessage (which also stamps disappearing
// expiration).
func (w *WhatsAppClient) sendInteractiveMessage(ctx context.Context, to waTypes.JID, interactive *waProto.InteractiveMessage) (whatsmeow.SendResponse, error) {
	additional := []waBinary.Node{
		{
			Tag: "biz",
			Content: []waBinary.Node{
				{
					Tag: "interactive",
					Attrs: waBinary.Attrs{
						"type": "native_flow",
						"v":    "1",
					},
					Content: []waBinary.Node{
						{
							Tag: "native_flow",
							Attrs: waBinary.Attrs{
								"v":    "9",
								"name": "mixed",
							},
						},
					},
				},
			},
		},
	}

	return w.sendMessage(ctx, to, &waProto.Message{
		InteractiveMessage: interactive,
	}, whatsmeow.SendRequestExtra{
		AdditionalNodes: &additional,
	})
}

func buildNativeFlowInteractive(body, footer string, nfButtons []*waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton) *waProto.InteractiveMessage {
	interactive := &waProto.InteractiveMessage{
		Body: &waProto.InteractiveMessage_Body{
			Text: proto.String(body),
		},
		InteractiveMessage: &waProto.InteractiveMessage_NativeFlowMessage_{
			NativeFlowMessage: &waProto.InteractiveMessage_NativeFlowMessage{
				Buttons:        nfButtons,
				MessageVersion: proto.Int32(1),
			},
		},
	}
	if strings.TrimSpace(footer) != "" {
		interactive.Footer = &waProto.InteractiveMessage_Footer{
			Text: proto.String(footer),
		}
	}
	return interactive
}

// SendButtons sends a WhatsApp InteractiveMessage containing NativeFlowMessage
// quick_reply buttons (max 10).
func (w *WhatsAppClient) SendButtons(ctx context.Context, to, body, footer string, buttons []QuickReplyButton, isAutomatic bool) (string, error) {
	if len(buttons) == 0 {
		return "", errors.New("at least one button is required")
	}
	if len(buttons) > 10 {
		return "", errors.New("at most 10 quick_reply buttons are allowed")
	}
	targetJID := parseTargetJID(to)
	nfButtons := make([]*waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(buttons))
	for i, btn := range buttons {
		text := strings.TrimSpace(btn.Text)
		if text == "" {
			continue
		}
		id := strings.TrimSpace(btn.ID)
		if id == "" {
			id = fmt.Sprintf("btn_%d", i+1)
		}
		params, err := json.Marshal(map[string]string{
			"display_text": text,
			"id":           id,
		})
		if err != nil {
			return "", err
		}
		paramsStr := string(params)
		nfButtons = append(nfButtons, &waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
			Name:             proto.String("quick_reply"),
			ButtonParamsJSON: &paramsStr,
		})
	}
	if len(nfButtons) == 0 {
		return "", errors.New("at least one non-empty button is required")
	}

	resp, err := w.sendInteractiveMessage(ctx, targetJID, buildNativeFlowInteractive(body, footer, nfButtons))
	if err != nil {
		return "", err
	}
	if isAutomatic && w.logger != nil {
		w.logger.LogSentMessage(resp.ID, targetJID.String(), "me", targetJID.String(), body, "text", "", isAutomatic, "")
	}
	return resp.ID, nil
}

// SendCTAURL sends a NativeFlowMessage with a single cta_url button.
func (w *WhatsAppClient) SendCTAURL(ctx context.Context, to, body, footer, displayText, url string, isAutomatic bool) (string, error) {
	return w.SendCTA(ctx, to, body, footer, []CTAButton{
		{Type: "cta_url", Text: displayText, URL: url},
	}, isAutomatic)
}

// SendCTACopy sends a NativeFlowMessage with a single cta_copy button.
func (w *WhatsAppClient) SendCTACopy(ctx context.Context, to, body, footer, displayText, copyCode string, isAutomatic bool) (string, error) {
	return w.SendCTA(ctx, to, body, footer, []CTAButton{
		{Type: "cta_copy", Text: displayText, CopyCode: copyCode},
	}, isAutomatic)
}

// SendCTA sends a NativeFlowMessage with 1-3 cta_url and/or cta_copy buttons.
func (w *WhatsAppClient) SendCTA(ctx context.Context, to, body, footer string, buttons []CTAButton, isAutomatic bool) (string, error) {
	if len(buttons) == 0 {
		return "", errors.New("at least one CTA button is required")
	}
	if len(buttons) > 3 {
		return "", errors.New("at most 3 CTA buttons are allowed")
	}
	targetJID := parseTargetJID(to)
	nfButtons := make([]*waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(buttons))
	for _, btn := range buttons {
		text := strings.TrimSpace(btn.Text)
		if text == "" {
			return "", errors.New("button text is required")
		}
		switch strings.TrimSpace(btn.Type) {
		case "cta_url":
			u := strings.TrimSpace(btn.URL)
			if u == "" {
				return "", errors.New("url is required for cta_url button")
			}
			params, err := json.Marshal(map[string]string{
				"display_text": text,
				"url":          u,
				"merchant_url": u,
			})
			if err != nil {
				return "", err
			}
			paramsStr := string(params)
			nfButtons = append(nfButtons, &waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
				Name:             proto.String("cta_url"),
				ButtonParamsJSON: &paramsStr,
			})
		case "cta_copy":
			code := strings.TrimSpace(btn.CopyCode)
			if code == "" {
				return "", errors.New("copyCode is required for cta_copy button")
			}
			params, err := json.Marshal(map[string]string{
				"display_text": text,
				"copy_code":    code,
			})
			if err != nil {
				return "", err
			}
			paramsStr := string(params)
			nfButtons = append(nfButtons, &waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
				Name:             proto.String("cta_copy"),
				ButtonParamsJSON: &paramsStr,
			})
		default:
			return "", fmt.Errorf("unsupported CTA button type %q (allowed: cta_url, cta_copy)", btn.Type)
		}
	}

	resp, err := w.sendInteractiveMessage(ctx, targetJID, buildNativeFlowInteractive(body, footer, nfButtons))
	if err != nil {
		return "", err
	}
	if isAutomatic && w.logger != nil {
		w.logger.LogSentMessage(resp.ID, targetJID.String(), "me", targetJID.String(), body, "text", "", isAutomatic, "")
	}
	return resp.ID, nil
}

// SendList sends a NativeFlowMessage single_select list menu (max 10 rows total).
func (w *WhatsAppClient) SendList(ctx context.Context, to, body, footer, buttonText string, sections []InteractiveSectionInput, isAutomatic bool) (string, error) {
	buttonText = strings.TrimSpace(buttonText)
	if buttonText == "" {
		buttonText = "Pilih Menu"
	}
	if len(sections) == 0 {
		return "", errors.New("at least one section is required")
	}
	totalRows := 0
	type jsonRow struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description,omitempty"`
	}
	type jsonSection struct {
		Title string    `json:"title,omitempty"`
		Rows  []jsonRow `json:"rows"`
	}
	jSections := make([]jsonSection, 0, len(sections))
	for si, sec := range sections {
		if len(sec.Rows) == 0 {
			continue
		}
		jRows := make([]jsonRow, 0, len(sec.Rows))
		for ri, row := range sec.Rows {
			title := strings.TrimSpace(row.Title)
			if title == "" {
				continue
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = fmt.Sprintf("row_%d_%d", si+1, ri+1)
			}
			jRows = append(jRows, jsonRow{
				ID:          id,
				Title:       title,
				Description: strings.TrimSpace(row.Description),
			})
			totalRows++
		}
		if len(jRows) > 0 {
			jSections = append(jSections, jsonSection{
				Title: strings.TrimSpace(sec.Title),
				Rows:  jRows,
			})
		}
	}
	if totalRows == 0 {
		return "", errors.New("at least one row is required")
	}
	if totalRows > 10 {
		return "", errors.New("at most 10 rows total are allowed in single_select")
	}

	params, err := json.Marshal(map[string]interface{}{
		"title":    buttonText,
		"sections": jSections,
	})
	if err != nil {
		return "", err
	}
	paramsStr := string(params)
	nfButtons := []*waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
		{
			Name:             proto.String("single_select"),
			ButtonParamsJSON: &paramsStr,
		},
	}

	targetJID := parseTargetJID(to)
	resp, err := w.sendInteractiveMessage(ctx, targetJID, buildNativeFlowInteractive(body, footer, nfButtons))
	if err != nil {
		return "", err
	}
	if isAutomatic && w.logger != nil {
		w.logger.LogSentMessage(resp.ID, targetJID.String(), "me", targetJID.String(), body, "text", "", isAutomatic, "")
	}
	return resp.ID, nil
}

// SendCarousel sends an InteractiveMessage containing a CarouselMessage (2-10 cards).
func (w *WhatsAppClient) SendCarousel(ctx context.Context, to, body, footer string, cards []InteractiveCardInput, isAutomatic bool) (string, error) {
	if len(cards) < 2 || len(cards) > 10 {
		return "", errors.New("carousel requires between 2 and 10 cards")
	}
	targetJID := parseTargetJID(to)
	protoCards := make([]*waProto.InteractiveMessage, 0, len(cards))

	for ci, card := range cards {
		if len(card.Buttons) == 0 {
			return "", fmt.Errorf("card %d requires at least 1 button", ci+1)
		}
		hasQuick := false
		hasCTA := false
		nfButtons := make([]*waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(card.Buttons))
		for bi, btn := range card.Buttons {
			text := strings.TrimSpace(btn.Text)
			if text == "" {
				return "", fmt.Errorf("card %d button %d text is required", ci+1, bi+1)
			}
			var btnName string
			var paramsBytes []byte
			var err error
			switch strings.TrimSpace(btn.Type) {
			case "", "quick_reply":
				hasQuick = true
				btnName = "quick_reply"
				id := strings.TrimSpace(btn.ID)
				if id == "" {
					id = fmt.Sprintf("card_%d_btn_%d", ci+1, bi+1)
				}
				paramsBytes, err = json.Marshal(map[string]string{"display_text": text, "id": id})
			case "cta_url":
				hasCTA = true
				btnName = "cta_url"
				u := strings.TrimSpace(btn.URL)
				if u == "" {
					return "", fmt.Errorf("card %d button %d url is required", ci+1, bi+1)
				}
				paramsBytes, err = json.Marshal(map[string]string{"display_text": text, "url": u, "merchant_url": u})
			case "cta_copy":
				hasCTA = true
				btnName = "cta_copy"
				code := strings.TrimSpace(btn.CopyCode)
				if code == "" {
					return "", fmt.Errorf("card %d button %d copyCode is required", ci+1, bi+1)
				}
				paramsBytes, err = json.Marshal(map[string]string{"display_text": text, "copy_code": code})
			default:
				return "", fmt.Errorf("card %d unsupported button type %q", ci+1, btn.Type)
			}
			if err != nil {
				return "", err
			}
			if hasQuick && hasCTA {
				return "", fmt.Errorf("card %d cannot mix quick_reply and cta buttons", ci+1)
			}
			pStr := string(paramsBytes)
			nfButtons = append(nfButtons, &waProto.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
				Name:             proto.String(btnName),
				ButtonParamsJSON: &pStr,
			})
		}

		cardMsg := &waProto.InteractiveMessage{
			Body: &waProto.InteractiveMessage_Body{
				Text: proto.String(card.Body),
			},
			InteractiveMessage: &waProto.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waProto.InteractiveMessage_NativeFlowMessage{
					Buttons:        nfButtons,
					MessageVersion: proto.Int32(1),
				},
			},
		}
		if strings.TrimSpace(card.Footer) != "" {
			cardMsg.Footer = &waProto.InteractiveMessage_Footer{
				Text: proto.String(card.Footer),
			}
		}

		var header *waProto.InteractiveMessage_Header
		if len(card.MediaData) > 0 {
			switch card.MediaType {
			case "video":
				uploaded, err := w.client.Upload(ctx, card.MediaData, whatsmeow.MediaVideo)
				if err != nil {
					return "", fmt.Errorf("card %d video upload: %w", ci+1, err)
				}
				header = &waProto.InteractiveMessage_Header{
					Title:              proto.String(card.Title),
					HasMediaAttachment: proto.Bool(true),
					Media: &waProto.InteractiveMessage_Header_VideoMessage{
						VideoMessage: &waProto.VideoMessage{
							Mimetype:      proto.String("video/mp4"),
							URL:           proto.String(uploaded.URL),
							DirectPath:    proto.String(uploaded.DirectPath),
							MediaKey:      uploaded.MediaKey,
							FileEncSHA256: uploaded.FileEncSHA256,
							FileSHA256:    uploaded.FileSHA256,
							FileLength:    proto.Uint64(uploaded.FileLength),
						},
					},
				}
			default:
				uploaded, err := w.client.Upload(ctx, card.MediaData, whatsmeow.MediaImage)
				if err != nil {
					return "", fmt.Errorf("card %d image upload: %w", ci+1, err)
				}
				header = &waProto.InteractiveMessage_Header{
					Title:              proto.String(card.Title),
					HasMediaAttachment: proto.Bool(true),
					Media: &waProto.InteractiveMessage_Header_ImageMessage{
						ImageMessage: &waProto.ImageMessage{
							Mimetype:      proto.String("image/jpeg"),
							URL:           proto.String(uploaded.URL),
							DirectPath:    proto.String(uploaded.DirectPath),
							MediaKey:      uploaded.MediaKey,
							FileEncSHA256: uploaded.FileEncSHA256,
							FileSHA256:    uploaded.FileSHA256,
							FileLength:    proto.Uint64(uploaded.FileLength),
						},
					},
				}
			}
		} else if strings.TrimSpace(card.Title) != "" {
			header = &waProto.InteractiveMessage_Header{
				Title: proto.String(card.Title),
			}
		}
		if header != nil {
			cardMsg.Header = header
		}
		protoCards = append(protoCards, cardMsg)
	}

	interactive := &waProto.InteractiveMessage{
		Body: &waProto.InteractiveMessage_Body{
			Text: proto.String(body),
		},
		InteractiveMessage: &waProto.InteractiveMessage_CarouselMessage_{
			CarouselMessage: &waProto.InteractiveMessage_CarouselMessage{
				Cards:          protoCards,
				MessageVersion: proto.Int32(1),
			},
		},
	}
	if strings.TrimSpace(footer) != "" {
		interactive.Footer = &waProto.InteractiveMessage_Footer{
			Text: proto.String(footer),
		}
	}

	resp, err := w.sendInteractiveMessage(ctx, targetJID, interactive)
	if err != nil {
		return "", err
	}
	if isAutomatic && w.logger != nil {
		w.logger.LogSentMessage(resp.ID, targetJID.String(), "me", targetJID.String(), body, "text", "", isAutomatic, "")
	}
	return resp.ID, nil
}

// SendAlbum sends a WhatsApp AlbumMessage (2+ images/videos) by first sending
// the AlbumMessage parent and then each child media linked via
// MessageAssociation (MEDIA_ALBUM). Falls back to SendImage/SendVideo for 1 item.
func (w *WhatsAppClient) SendAlbum(ctx context.Context, to string, items []AlbumMediaInput, caption string, isAutomatic bool) (string, []AlbumItemResult, error) {
	if len(items) == 0 {
		return "", nil, errors.New("at least one media item is required")
	}
	if len(items) == 1 {
		item := items[0]
		capText := item.Caption
		if capText == "" {
			capText = caption
		}
		var id string
		var err error
		if item.MediaType == "video" {
			id, err = w.SendVideo(ctx, to, item.Data, capText, item.MediaURL, isAutomatic)
		} else {
			id, err = w.SendImage(ctx, to, item.Data, capText, item.MediaURL, isAutomatic)
		}
		if err != nil {
			return "", nil, err
		}
		return id, []AlbumItemResult{{
			MsgID:     id,
			MediaURL:  item.MediaURL,
			MediaType: item.MediaType,
			Caption:   capText,
		}}, nil
	}

	targetJID := parseTargetJID(to)
	var expectedImages, expectedVideos uint32
	for _, it := range items {
		if it.MediaType == "video" {
			expectedVideos++
		} else {
			expectedImages++
		}
	}

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", nil, err
	}

	parentResp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		AlbumMessage: &waProto.AlbumMessage{
			ExpectedImageCount: proto.Uint32(expectedImages),
			ExpectedVideoCount: proto.Uint32(expectedVideos),
		},
		MessageContextInfo: &waProto.MessageContextInfo{
			MessageSecret: secret,
		},
	})
	if err != nil {
		return "", nil, fmt.Errorf("send album parent: %w", err)
	}

	results := make([]AlbumItemResult, 0, len(items))
	for i, item := range items {
		itemCap := item.Caption
		if i == 0 && itemCap == "" && caption != "" {
			itemCap = caption
		}
		assoc := &waProto.MessageContextInfo{
			MessageAssociation: &waProto.MessageAssociation{
				AssociationType: waProto.MessageAssociation_MEDIA_ALBUM.Enum(),
				ParentMessageKey: &waCommon.MessageKey{
					RemoteJID: proto.String(targetJID.String()),
					FromMe:    proto.Bool(true),
					ID:        proto.String(parentResp.ID),
				},
				MessageIndex: proto.Int32(int32(i)),
			},
		}

		var childMsg *waProto.Message
		mediaType := item.MediaType
		if mediaType == "video" {
			uploaded, uErr := w.client.Upload(ctx, item.Data, whatsmeow.MediaVideo)
			if uErr != nil {
				return "", nil, fmt.Errorf("upload album video %d: %w", i+1, uErr)
			}
			childMsg = &waProto.Message{
				VideoMessage: &waProto.VideoMessage{
					Caption:       proto.String(itemCap),
					Mimetype:      proto.String("video/mp4"),
					URL:           proto.String(uploaded.URL),
					DirectPath:    proto.String(uploaded.DirectPath),
					MediaKey:      uploaded.MediaKey,
					FileEncSHA256: uploaded.FileEncSHA256,
					FileSHA256:    uploaded.FileSHA256,
					FileLength:    proto.Uint64(uploaded.FileLength),
				},
				MessageContextInfo: assoc,
			}
		} else {
			mediaType = "image"
			uploaded, uErr := w.client.Upload(ctx, item.Data, whatsmeow.MediaImage)
			if uErr != nil {
				return "", nil, fmt.Errorf("upload album image %d: %w", i+1, uErr)
			}
			childMsg = &waProto.Message{
				ImageMessage: &waProto.ImageMessage{
					Caption:       proto.String(itemCap),
					Mimetype:      proto.String("image/jpeg"),
					URL:           proto.String(uploaded.URL),
					DirectPath:    proto.String(uploaded.DirectPath),
					MediaKey:      uploaded.MediaKey,
					FileEncSHA256: uploaded.FileEncSHA256,
					FileSHA256:    uploaded.FileSHA256,
					FileLength:    proto.Uint64(uploaded.FileLength),
				},
				MessageContextInfo: assoc,
			}
		}

		childResp, cErr := w.sendMessage(ctx, targetJID, childMsg)
		if cErr != nil {
			return "", nil, fmt.Errorf("send album item %d: %w", i+1, cErr)
		}
		results = append(results, AlbumItemResult{
			MsgID:     childResp.ID,
			MediaURL:  item.MediaURL,
			MediaType: mediaType,
			Caption:   itemCap,
		})
	}

	if isAutomatic && w.logger != nil {
		w.logger.LogSentMessage(parentResp.ID, targetJID.String(), "me", targetJID.String(), caption, "album", "", isAutomatic, "")
	}
	return parentResp.ID, results, nil
}

// SendPollVote votes on a poll. pollMsgInfo must describe the original poll
// creation message (ID, chat, sender, isFromMe).
func (w *WhatsAppClient) SendPollVote(ctx context.Context, pollMsgInfo waTypes.MessageInfo, optionNames []string) error {
	vote, err := w.client.BuildPollVote(ctx, &pollMsgInfo, optionNames)
	if err != nil {
		return err
	}
	_, err = w.sendMessage(ctx, pollMsgInfo.Chat, vote)
	return err
}

// SendLocation shares a static location pin.
func (w *WhatsAppClient) SendLocation(ctx context.Context, to string, latitude, longitude float64, name, address string) (string, error) {
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		LocationMessage: &waProto.LocationMessage{
			DegreesLatitude:  proto.Float64(latitude),
			DegreesLongitude: proto.Float64(longitude),
			Name:             proto.String(name),
			Address:          proto.String(address),
		},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// SendLiveLocation starts sharing a live location. Updates are sent as new
// LiveLocationMessages with increasing sequence numbers; StopLiveLocation
// (sequence -1) ends the share.
func (w *WhatsAppClient) SendLiveLocation(ctx context.Context, to string, latitude, longitude float64, caption string, sequence int64) (string, error) {
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		LiveLocationMessage: &waProto.LiveLocationMessage{
			DegreesLatitude:  proto.Float64(latitude),
			DegreesLongitude: proto.Float64(longitude),
			Caption:          proto.String(caption),
			SequenceNumber:   proto.Int64(sequence),
		},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// StopLiveLocation terminates an ongoing live location share.
func (w *WhatsAppClient) StopLiveLocation(ctx context.Context, to string, latitude, longitude float64, caption string) error {
	_, err := w.SendLiveLocation(ctx, to, latitude, longitude, caption, -1)
	return err
}

type ContactPair struct {
	DisplayName string
	VCard       string
	Phone       string
}

// BuildVCard creates a minimal vCard 3.0 payload from a name and phone number.
func BuildVCard(name, phone string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:" + name + "\r\n"
	if digits != "" {
		card += "TEL;type=CELL;waid=" + digits + ":" + phone + "\r\n"
	}
	return card + "END:VCARD\r\n"
}

// SendContact shares a single contact card. If vcard is empty it is generated
// from displayName + phone.
func (w *WhatsAppClient) SendContact(ctx context.Context, to, displayName, phone, vcard string) (string, error) {
	if vcard == "" {
		vcard = BuildVCard(displayName, phone)
	}
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		ContactMessage: &waProto.ContactMessage{
			DisplayName: proto.String(displayName),
			Vcard:       proto.String(vcard),
		},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// SendContacts shares multiple contact cards at once.
func (w *WhatsAppClient) SendContacts(ctx context.Context, to, displayName string, contacts []ContactPair) (string, error) {
	cards := make([]*waProto.ContactMessage, 0, len(contacts))
	for _, c := range contacts {
		vcard := c.VCard
		if vcard == "" {
			vcard = BuildVCard(c.DisplayName, c.Phone)
		}
		cards = append(cards, &waProto.ContactMessage{
			DisplayName: proto.String(c.DisplayName),
			Vcard:       proto.String(vcard),
		})
	}
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		ContactsArrayMessage: &waProto.ContactsArrayMessage{
			DisplayName: proto.String(displayName),
			Contacts:    cards,
		},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// SendViewOnceMedia sends an image or video as view-once (kind: "image" or
// "video"). View-once bubbles cannot carry captions per WhatsApp policy.
func (w *WhatsAppClient) SendViewOnceMedia(ctx context.Context, to, kind string, data []byte, mediaURL string) (string, error) {
	mediaType := whatsmeow.MediaImage
	if kind == "video" {
		mediaType = whatsmeow.MediaVideo
	}
	uploaded, err := w.client.Upload(ctx, data, mediaType)
	if err != nil {
		return "", err
	}

	var inner *waProto.Message
	if kind == "video" {
		inner = &waProto.Message{VideoMessage: &waProto.VideoMessage{
			Mimetype:      proto.String("video/mp4"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
		}}
	} else {
		inner = &waProto.Message{ImageMessage: &waProto.ImageMessage{
			Mimetype:      proto.String("image/jpeg"),
			URL:           proto.String(uploaded.URL),
			DirectPath:    proto.String(uploaded.DirectPath),
			MediaKey:      uploaded.MediaKey,
			FileEncSHA256: uploaded.FileEncSHA256,
			FileSHA256:    uploaded.FileSHA256,
			FileLength:    proto.Uint64(uploaded.FileLength),
		}}
	}

	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		ViewOnceMessageV2: &waProto.FutureProofMessage{Message: inner},
	})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// SendGIF sends a silent MP4 as an animated GIF (WhatsApp represents GIFs as
// MP4 videos with gifPlayback + attribution). Caller must transcode source
// GIF bytes to MP4 first.
func (w *WhatsAppClient) SendGIF(ctx context.Context, to string, data []byte, caption string, mediaURL string) (string, error) {
	uploaded, err := w.client.Upload(ctx, data, whatsmeow.MediaVideo)
	if err != nil {
		return "", err
	}
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, &waProto.Message{
		VideoMessage: &waProto.VideoMessage{
			Mimetype:       proto.String("video/mp4"),
			URL:            proto.String(uploaded.URL),
			DirectPath:     proto.String(uploaded.DirectPath),
			MediaKey:       uploaded.MediaKey,
			FileEncSHA256:  uploaded.FileEncSHA256,
			FileSHA256:     uploaded.FileSHA256,
			FileLength:     proto.Uint64(uploaded.FileLength),
			GifPlayback:    proto.Bool(true),
			GifAttribution: waProto.VideoMessage_GIPHY.Enum(),
		},
	})
	if err != nil {
		return "", err
	}
	w.log(resp.ID, targetJID.String(), caption, "gif", mediaURL, false, "")
	return resp.ID, nil
}

// ForwardMessage re-sends a stored raw message proto to another chat with the
// forwarded flag set, mirroring WhatsApp's native forward.
func (w *WhatsAppClient) ForwardMessage(ctx context.Context, to string, rawProto []byte) (string, error) {
	var orig waProto.Message
	if err := proto.Unmarshal(rawProto, &orig); err != nil {
		return "", fmt.Errorf("failed to decode stored message: %w", err)
	}
	clone := proto.Clone(&orig).(*waProto.Message)
	markForwarded(clone)
	targetJID := parseTargetJID(to)
	resp, err := w.sendMessage(ctx, targetJID, clone)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

// markForwarded sets the forwarded flag on whichever submessage carries a
// ContextInfo, converting plain conversations to ExtendedTextMessage so the
// flag survives.
func markForwarded(msg *waProto.Message) {
	if msg.GetConversation() != "" {
		msg.ExtendedTextMessage = &waProto.ExtendedTextMessage{
			Text: proto.String(msg.GetConversation()),
			ContextInfo: &waProto.ContextInfo{
				IsForwarded:     proto.Bool(true),
				ForwardingScore: proto.Uint32(1),
			},
		}
		msg.Conversation = nil
		return
	}
	if ci := getContextInfoForForward(msg); ci != nil {
		ci.IsForwarded = proto.Bool(true)
		if ci.GetForwardingScore() == 0 {
			ci.ForwardingScore = proto.Uint32(1)
		} else {
			ci.ForwardingScore = proto.Uint32(ci.GetForwardingScore() + 1)
		}
	}
}

func getContextInfoForForward(msg *waProto.Message) *waProto.ContextInfo {
	switch {
	case msg.GetExtendedTextMessage() != nil:
		if msg.GetExtendedTextMessage().ContextInfo == nil {
			msg.GetExtendedTextMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetExtendedTextMessage().ContextInfo
	case msg.GetImageMessage() != nil:
		if msg.GetImageMessage().ContextInfo == nil {
			msg.GetImageMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetImageMessage().ContextInfo
	case msg.GetVideoMessage() != nil:
		if msg.GetVideoMessage().ContextInfo == nil {
			msg.GetVideoMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetVideoMessage().ContextInfo
	case msg.GetAudioMessage() != nil:
		if msg.GetAudioMessage().ContextInfo == nil {
			msg.GetAudioMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetAudioMessage().ContextInfo
	case msg.GetDocumentMessage() != nil:
		if msg.GetDocumentMessage().ContextInfo == nil {
			msg.GetDocumentMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetDocumentMessage().ContextInfo
	case msg.GetStickerMessage() != nil:
		if msg.GetStickerMessage().ContextInfo == nil {
			msg.GetStickerMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetStickerMessage().ContextInfo
	case msg.GetLocationMessage() != nil:
		if msg.GetLocationMessage().ContextInfo == nil {
			msg.GetLocationMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetLocationMessage().ContextInfo
	case msg.GetContactMessage() != nil:
		if msg.GetContactMessage().ContextInfo == nil {
			msg.GetContactMessage().ContextInfo = &waProto.ContextInfo{}
		}
		return msg.GetContactMessage().ContextInfo
	}
	return nil
}

func parseTargetJID(to string) waTypes.JID {
	targetJID, err := waTypes.ParseJID(to)
	if err != nil || targetJID.IsEmpty() {
		targetJID = waTypes.NewJID(to, waTypes.DefaultUserServer)
	}
	return targetJID
}
