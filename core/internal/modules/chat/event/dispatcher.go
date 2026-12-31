package event

import (
	"context"
	"fmt"
	"go.mau.fi/whatsmeow/types"

	"sync"
	"time"

	"go.mau.fi/whatsmeow/types/events"

	aiservice "wa-bot/internal/modules/ai/service"
	automationrepo "wa-bot/internal/modules/automation/repository"
	chatmodel "wa-bot/internal/modules/chat/model"
	chatrepo "wa-bot/internal/modules/chat/repository"
	chatsvc "wa-bot/internal/modules/chat/service"
	comrepo "wa-bot/internal/modules/community/repository"
	grouprepo "wa-bot/internal/modules/group/repository"
	histservice "wa-bot/internal/modules/history/service"
	settingsrepo "wa-bot/internal/modules/settings/repository"
	statusrepo "wa-bot/internal/modules/status/repository"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
)

type HTTPServer interface {
	BroadcastMessage(msgType string, payload interface{})
	SaveAndBroadcastMessage(msg *chatrepo.Message)
}

// AccountEvents is notified about account link changes so per-account data
// can follow the linked phone number.
type AccountEvents interface {
	HandlePaired(phone string)
	HandleLoggedOut()
}

type WhatsAppEventHandler struct {
	accounts                AccountEvents
	stateRepo               automationrepo.UserStateRepository
	waClient                *whatsapp.WhatsAppClient
	msgStore                *chatrepo.MessageStore
	groupStore              *grouprepo.Store
	communityStore          *comrepo.Store
	statusStore             *statusrepo.Store
	httpServer              HTTPServer
	storage                 storage.StorageRepository
	luaService              LuaService
	aiClient                *aiservice.AIClient
	historySync             *histservice.HistorySyncService
	mediaRetries            *histservice.MediaRetryHub
	settingsRepo            settingsrepo.Repository
	statusRepair            sync.Once
	groupSync               groupSync
	botIdentity             *chatsvc.BotIdentityService
	botTypingMu             sync.Mutex
	botTyping               *BotTypingTracker
	museMetaMu              sync.Mutex
	museMeta                *MuseMetadataController
	museStatus              *MuseStatusTracker
	museApprovals           *MuseApprovalManager
	museEpoch               uint64
	museEpochCtx            context.Context
	museEpochCancel         context.CancelFunc
	museJobQueue            []museMediaJob
	museWorkerRunning       bool
	museWorkerDone          chan struct{}
	museEncryptedDownloader      func(ctx context.Context, directPath string, encHash, fileHash, mediaKey []byte) ([]byte, error)
	museEncryptedVideoDownloader func(ctx context.Context, directPath string, encHash, fileHash, mediaKey []byte) ([]byte, error)
	aiEncryptedDownloader        func(ctx context.Context, directPath string, encHash, fileHash, mediaKey []byte) ([]byte, error)
}

type LuaService interface {
	ExecuteTriggers(ctx context.Context, msg *chatmodel.IncomingMessage) (bool, error)
	TestTrigger(ctx context.Context, pattern, script, message string) (map[string]interface{}, error)
}

func NewWhatsAppEventHandler(
	stateRepo automationrepo.UserStateRepository,
	waClient *whatsapp.WhatsAppClient,
	storage storage.StorageRepository,
) *WhatsAppEventHandler {
	return &WhatsAppEventHandler{
		stateRepo: stateRepo,
		waClient:  waClient,
		storage:   storage,
	}
}

func (h *WhatsAppEventHandler) SetMessageStore(msgStore *chatrepo.MessageStore) {
	h.msgStore = msgStore
}

func (h *WhatsAppEventHandler) SetGroupStore(s *grouprepo.Store) {
	h.groupStore = s
}

func (h *WhatsAppEventHandler) SetCommunityStore(s *comrepo.Store) {
	h.communityStore = s
}

func (h *WhatsAppEventHandler) SetStatusStore(s *statusrepo.Store) {
	h.statusStore = s
}

func (h *WhatsAppEventHandler) SetHTTPServer(server HTTPServer) {
	h.httpServer = server
}

func (h *WhatsAppEventHandler) SetLuaService(luaService LuaService) {
	h.luaService = luaService
}

func (h *WhatsAppEventHandler) SetAIClient(client *aiservice.AIClient) {
	h.aiClient = client
}

func (h *WhatsAppEventHandler) SetSettingsRepo(repo settingsrepo.Repository) {
	h.settingsRepo = repo
}

func (h *WhatsAppEventHandler) SetBotIdentityService(svc *chatsvc.BotIdentityService) {
	h.botIdentity = svc
}

func (h *WhatsAppEventHandler) SetAccountEvents(a AccountEvents) {
	h.accounts = a
}

func (h *WhatsAppEventHandler) SetHistorySyncService(service *histservice.HistorySyncService) {
	h.historySync = service
}

// SetMediaRetryHub is where the phone's answers to "upload this media again"
// requests are passed on to.
func (h *WhatsAppEventHandler) SetMediaRetryHub(hub *histservice.MediaRetryHub) {
	h.mediaRetries = hub
}

func (h *WhatsAppEventHandler) HandleEvent(evt interface{}) {
	// Fix ticks written before per-stage receipts existed once per run. Any
	// event will do: the connected event can fire before the store is bound.
	if h.msgStore != nil {
		h.statusRepair.Do(func() { go h.repairGroupStatuses() })
		h.syncJoinedGroups()
	}
	switch v := evt.(type) {
	case *events.MediaRetry:
		if h.mediaRetries != nil {
			h.mediaRetries.Deliver(v)
		}
	case *events.PairSuccess:
		// Must run synchronously: the account data dir has to be bound before
		// the first history sync / messages of the new account are stored.
		if h.accounts != nil {
			h.accounts.HandlePaired(v.ID.User)
		}
		h.groupSync.reset()
	case *events.Disconnected:
		h.StopBotTyping()
		h.ClearMuseTransient()
	case *events.LoggedOut:
		h.StopBotTyping()
		h.ResetMuseAccount()
		// Unlinked from the phone. Reset off the receive loop: it disconnects.
		if h.accounts != nil {
			go h.accounts.HandleLoggedOut()
		}
	case *events.Message:
		if h.historySync != nil {
			if notif := v.Message.GetProtocolMessage().GetHistorySyncNotification(); notif != nil {
				h.historySync.StageNotification(v.Info.ID, notif)
			}
		}

		// Reactions and poll votes are metadata updates on existing messages,
		// not new messages: process them even when IsFromMe (echo from the
		// phone or another linked device) and never render them as bubbles.
		if rm := v.Message.GetReactionMessage(); rm != nil {
			h.handleReaction(v, rm)
			return
		}
		if v.Message.GetEncReactionMessage() != nil {
			h.handleAnnouncementReaction(v)
			return
		}
		if v.Message.GetPollUpdateMessage() != nil {
			h.handlePollUpdate(v)
			return
		}
		if pm := v.Message.GetPinInChatMessage(); pm != nil {
			h.handlePinInChat(v, pm)
			return
		}

		// Status (story) updates arrive on the status broadcast chat; own
		// statuses posted from the phone are IsFromMe and must be kept.
		if v.Info.Chat.String() == types.StatusBroadcastJID.String() {
			h.handleStatusMessage(v)
			return
		}

		// Channel (newsletter) posts are one-way broadcasts: surface them as
		// channel_message events, never as chat messages.
		if v.Info.Chat.Server == types.NewsletterServer {
			h.handleChannelMessage(v)
			return
		}

		// Decode AI_METADATA_OPERATION off the message path before any logging or contact/DB work.
		if isAIMetadataOperation(v.Message) {
			h.handleAIMetadataEvent(v)
			return
		}

		fmt.Printf("\n[MSG_IN] ID: %s | From: %s | Alt: %s | Group: %v\n", v.Info.ID, v.Info.Sender.String(), v.Info.SenderAlt.String(), v.Info.IsGroup)

		// Save LID mapping for all messages (both private and group)
		if h.msgStore != nil {
			sender := v.Info.Sender.ToNonAD()
			alt := v.Info.SenderAlt.ToNonAD()

			if !alt.IsEmpty() {
				fmt.Printf("[MAP_DEBUG] Checking: %s | Alt: %s\n", sender.String(), alt.String())

				// Server-agnostic mapping: if one is PN (s.whatsapp.net) and other is not, it's a mapping
				if sender.Server == "s.whatsapp.net" && alt.Server != "s.whatsapp.net" {
					h.msgStore.SaveLIDMapping(alt.String(), sender.String())
					fmt.Printf("[MAP_SAVE] Linked LID %s to PN %s\n", alt.String(), sender.String())
				} else if alt.Server == "s.whatsapp.net" && sender.Server != "s.whatsapp.net" {
					h.msgStore.SaveLIDMapping(sender.String(), alt.String())
					fmt.Printf("[MAP_SAVE] Linked LID %s to PN %s\n", sender.String(), alt.String())
				}
			}
		}

		if v.Message.GetEncCommentMessage() != nil && !h.openComment(v) {
			return
		}
		h.handleMessage(v)
	case *events.Connected:
		// Ticks written before per-member receipts existed can be too far
		// ahead; fix them once per run.
		h.statusRepair.Do(func() { go h.repairGroupStatuses() })
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			h.museController().MaybeFetchABProfile(ctx)
			h.museController().MaybeBootstrap(ctx)
		}()
	case *events.Receipt:
		h.handleReceipt(v)
	case *events.Contact:
		h.handleContact(v)
	case *events.HistorySync:
		if h.historySync != nil {
			if err := h.historySync.StageData(v.Data); err != nil {
				fmt.Printf("[HISTORY] Failed to stage event: %v\n", err)
			}
		}
	case *events.Pin:
		h.handlePin(v)
	case *events.Mute:
		h.handleMute(v)
	case *events.Archive:
		h.handleArchive(v)
	case *events.MarkChatAsRead:
		h.handleMarkChatAsRead(v)
	case *events.DeleteChat:
		h.handleDeleteChat(v)
	case *events.ClearChat:
		h.handleClearChat(v)
	case *events.DeleteForMe:
		h.handleDeleteForMe(v)
	case *events.Star:
		h.handleStar(v)
	case *events.AppState:
		h.handleAppState(v)
	case *events.PushName:
		h.handlePushName(v)
	case *events.UserAbout:
		h.handleUserAbout(v)
	case *events.UnarchiveChatsSetting:
		h.handleUnarchiveChatsSetting(v)
	case *events.GroupInfo:
		h.handleGroupInfo(v)
	case *events.JoinedGroup:
		h.handleJoinedGroup(v)
	case *events.Picture:
		h.handlePictureChange(v)
	case *events.NewsletterJoin:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "joined"})
		}
	case *events.NewsletterLeave:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "left"})
		}
	case *events.NewsletterMuteChange:
		if h.httpServer != nil {
			h.httpServer.BroadcastMessage("channels_changed", map[string]string{"reason": "mute"})
		}
	case *events.NewsletterLiveUpdate:
		h.handleChannelLiveUpdate(v)
	case *events.ChatPresence:
		h.handleChatPresence(v)
	case *events.Presence:
		h.handlePresence(v)
	}
}
