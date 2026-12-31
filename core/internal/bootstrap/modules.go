package bootstrap

import (
	"strings"

	"github.com/gorilla/mux"

	"wa-bot/internal/config"
	"wa-bot/internal/modules/ai"
	"wa-bot/internal/modules/apikey"
	"wa-bot/internal/modules/auth"
	authsvc "wa-bot/internal/modules/auth/service"
	"wa-bot/internal/modules/automation"
	"wa-bot/internal/modules/backup"
	"wa-bot/internal/modules/call"
	callmodel "wa-bot/internal/modules/call/model"
	"wa-bot/internal/modules/channel"
	"wa-bot/internal/modules/chat"
	chatevent "wa-bot/internal/modules/chat/event"
	chatsvc "wa-bot/internal/modules/chat/service"
	"wa-bot/internal/modules/community"
	"wa-bot/internal/modules/contact"
	"wa-bot/internal/modules/cron"
	"wa-bot/internal/modules/group"
	grouprepo "wa-bot/internal/modules/group/repository"
	"wa-bot/internal/modules/history"
	"wa-bot/internal/modules/media"
	"wa-bot/internal/modules/settings"
	settingsmodel "wa-bot/internal/modules/settings/model"
	"wa-bot/internal/modules/status"
	"wa-bot/internal/modules/system"
	"wa-bot/internal/modules/webhook"
	platformmedia "wa-bot/internal/platform/media"
	"wa-bot/internal/platform/redis"
	"wa-bot/internal/platform/storage"
	"wa-bot/internal/platform/whatsapp"
	"wa-bot/internal/platform/ws"
)

type Modules struct {
	Settings   *settings.Module
	APIKey     *apikey.Module
	AI         *ai.Module
	Automation *automation.Module
	Cron       *cron.Module
	Webhook    *webhook.Module
	Call       *call.Module
	Backup     *backup.Module
	Group      *group.Module
	Community  *community.Module
	Channel    *channel.Module
	Status     *status.Module
	Chat       *chat.Module
	Contact    *contact.Module
	History    *history.Module
	Auth       *auth.Module
	System     *system.Module
	Media      *media.Module

	EventHandler *chatevent.WhatsAppEventHandler
}

type callPeerResolver struct {
	groups *grouprepo.Store
	names  *chatsvc.NameService
}

func (r callPeerResolver) ResolveCallPeer(log *callmodel.CallLog) (string, string) {
	if log.GroupJID != "" {
		name := ""
		if r.groups != nil {
			if g, err := r.groups.GetGroupCache(log.GroupJID); err == nil {
				name = strings.TrimSpace(g.Name)
			}
		}
		return log.GroupJID, name
	}
	return r.names.ResolvePeerName(log.Target)
}

func initModules(
	cfg *config.EnvConfig,
	dbs *Databases,
	mediaRT *MediaRuntime,
	waClient *whatsapp.WhatsAppClient,
	hub *ws.Hub,
) (*Modules, error) {
	storageRepo := mediaRT.Media
	stateRepo := storage.NewInMemoryUserState()
	mediaDownloader := platformmedia.NewMediaDownloader(storageRepo)
	redisService := redis.NewRedisService(cfg)

	settingsMod := settings.NewModule(dbs.AppDB, hub)
	if err := SeedDefaultSettings(settingsMod); err != nil {
		return nil, err
	}
	apiKeyMod := apikey.NewModule(dbs.AppDB)
	aiMod := ai.NewModule(settingsMod.Repo, storageRepo)
	automationMod := automation.NewModule(
		dbs.AppDB,
		waClient,
		stateRepo,
		storageRepo,
		aiMod.Gemini,
		aiMod.TextRouter,
		mediaDownloader,
		redisService,
		dbs.LuaDB,
	)
	cronMod := cron.NewModule(dbs.AppDB, automationMod.Lua)
	webhookMod := webhook.NewModule(dbs.AppDB, automationMod.Lua)
	callMod := call.NewModule(dbs.AppDB, waClient, cfg, settingsMod.Repo, hub)
	backupMod := backup.NewModule(config.AccountsRoot, mediaRT.Wrapper.Store(), hub)

	groupRepo := grouprepo.NewStore(dbs.MsgDB)
	chatMod, err := chat.NewModule(dbs.MsgDB, waClient, cfg, storageRepo, groupRepo, settingsMod.Repo, hub)
	if err != nil {
		return nil, err
	}
	callMod.Handler.SetPeerResolver(callPeerResolver{groups: groupRepo, names: chatMod.Names})

	groupMod := group.NewModule(dbs.MsgDB, chatMod.Store, waClient, hub, chatMod.Names)
	communityMod := community.NewModule(dbs.MsgDB, groupMod.Repo, groupMod.Handler, waClient, hub)
	channelMod := channel.NewModule(waClient, hub)
	statusMod := status.NewModule(dbs.MsgDB, waClient, storageRepo, hub, chatMod.Handler)
	contactMod := contact.NewModule(chatMod.Store, chatMod.Names)
	historyMod := history.NewModule(waClient, chatMod.Store, storageRepo, hub)
	mediaMod := media.NewModule(storageRepo, chatMod.ChatHandler.ServeHistoricalMedia)

	acctMgr := authsvc.NewManager(config.AccountsRoot, chatMod.Store, storageRepo, waClient, hub, callMod.Service)
	acctMgr.OnSwitch(historyMod.Sync.Reload)
	acctMgr.OnSwitch(historyMod.Media.Reload)
	sessionSvc := authsvc.NewSessionService(waClient, hub)
	acctMgr.SetPairingStarter(sessionSvc.HandleSession)
	authMod := auth.NewModule(waClient, acctMgr, sessionSvc, hub)

	systemMod := system.NewModule(waClient, dbs.MsgDB, storageRepo, automationMod.Repo != nil)
	systemMod.Handler.SetBotAvatarResolver(chatMod.BotIdentity.BotAvatarPath)
	chatMod.BotIdentity.SetAvatarInvalidator(systemMod.Handler.InvalidateAvatar)
	settingsMod.Handler.SetOnChange(func(changed map[string]string) {
		_, idChanged := changed[settingsmodel.SettingMuseCustomIdentity]
		_, animChanged := changed[settingsmodel.SettingMuseAnimateAvatar]
		if idChanged || animChanged {
			chatMod.BotIdentity.BumpSettingEpoch()
		}
	})

	// Bind initial account folder before WhatsApp connects.
	if waClient.IsLoggedIn() {
		err = acctMgr.BindAccount(waClient.Phone())
	} else {
		err = acctMgr.BindPending()
	}
	if err != nil {
		return nil, err
	}

	waClient.SetLogger(chatMod.Handler)

	ev := chatevent.NewWhatsAppEventHandler(stateRepo, waClient, storageRepo)
	ev.SetMessageStore(chatMod.Store)
	ev.SetGroupStore(groupMod.Repo)
	ev.SetCommunityStore(communityMod.Repo)
	ev.SetStatusStore(statusMod.Repo)
	ev.SetHTTPServer(chatMod.Handler)
	ev.SetSettingsRepo(settingsMod.Repo)
	ev.SetBotIdentityService(chatMod.BotIdentity)
	ev.SetLuaService(automationMod.Lua)
	ev.SetAIClient(aiMod.AIClient)
	ev.SetAccountEvents(acctMgr)
	ev.SetHistorySyncService(historyMod.Sync)
	ev.SetMediaRetryHub(historyMod.MediaRetries)
	acctMgr.OnSwitch(func() {
		ev.StopBotTyping()
		ev.ResetMuseAccount()
		chatMod.BotIdentity.BumpSettingEpoch()
		go ev.RunAIRepair()
	})
	chatMod.Handler.SetOnOutgoingSaved(ev.ObserveOutgoing)
	chatMod.Handler.SetOnChatOpened(ev.OnChatOpened)
	chatMod.Handler.SetApprovalHandlers(
		ev.MuseApprovalManager().List,
		ev.MuseApprovalManager().Decide,
	)
	mediaRT.OnShutdown(ev.ShutdownBotTyping)
	mediaRT.OnShutdown(ev.ShutdownMuseStatus)
	if waClient.IsLoggedIn() {
		go ev.RunAIRepair()
	}

	return &Modules{
		Settings:     settingsMod,
		APIKey:       apiKeyMod,
		AI:           aiMod,
		Automation:   automationMod,
		Cron:         cronMod,
		Webhook:      webhookMod,
		Call:         callMod,
		Backup:       backupMod,
		Group:        groupMod,
		Community:    communityMod,
		Channel:      channelMod,
		Status:       statusMod,
		Chat:         chatMod,
		Contact:      contactMod,
		History:      historyMod,
		Auth:         authMod,
		System:       systemMod,
		Media:        mediaMod,
		EventHandler: ev,
	}, nil
}

func (m *Modules) RegisterRoutes(root *mux.Router, hub *ws.Hub) {
	api := root.PathPrefix("/api").Subrouter()
	m.Chat.RegisterRoutes(api)
	m.Contact.RegisterRoutes(api)
	m.History.RegisterRoutes(api)
	m.Group.RegisterRoutes(api)
	m.Community.RegisterRoutes(api)
	m.Channel.RegisterRoutes(api)
	m.Status.RegisterRoutes(api)
	m.Auth.RegisterRoutes(api)
	m.System.RegisterRoutes(api)
	m.Settings.RegisterRoutes(api)
	m.Automation.RegisterRoutes(api)
	m.Cron.RegisterRoutes(api)
	m.Webhook.RegisterRoutes(api, root)
	m.AI.RegisterRoutes(api)
	m.Backup.RegisterRoutes(api)
	m.APIKey.RegisterRoutes(api)
	m.Call.RegisterRoutes(api, root, m.APIKey.Middleware)
	m.Media.RegisterRoutes(api, root)
	root.HandleFunc("/ws", hub.ServeWS)
}
