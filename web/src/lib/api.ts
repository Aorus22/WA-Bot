const getApiBase = () => {
	// Electron desktop mode: use discovered backend port
	if (typeof window !== "undefined") {
		const port = (window as any).__BACKEND_PORT__ as number | undefined
		if (port) return `http://localhost:${port}/api`
	}

	const envUrl = import.meta.env.VITE_API_URL
	if (envUrl) return envUrl

	if (typeof window !== "undefined") {
		// Electron file:// has origin "null" — need explicit fallback
		const origin = window.location.origin
		if (origin && origin !== "null" && origin !== "file://") {
			return `${origin}/api`
		}
		// Desktop fallback: try common backend ports before port is discovered
		return "http://localhost:8080/api"
	}
	return "http://localhost:8080/api"
}

export function setBackendPort(port: number) {
	if (typeof window !== "undefined") {
		;(window as any).__BACKEND_PORT__ = port
	}
}

export type ReactionEntry = {
	emoji: string
	senders: string[]
}

export type PollMeta = {
	question: string
	options: Array<{ name: string }>
	multiSelect: boolean
	votes?: Record<string, string[]>
}

export type LocationMeta = {
	latitude: number
	longitude: number
	name?: string
	address?: string
	live?: boolean
	thumbnailUrl?: string
}

export type ContactMeta = {
	displayName?: string
	contacts: Array<{ displayName: string; vcard?: string }>
}

export type ViewOnceMeta = {
	mediaType: string
	viewed: boolean
}

export type LinkPreviewMeta = {
	url: string
	title?: string
	description?: string
	thumbnailUrl?: string
}

export type AlbumItemMeta = {
	msgId: string
	mediaUrl: string
	mediaType: "image" | "video"
	thumbnail?: string
	caption?: string
}

export type AlbumMeta = {
	items: AlbumItemMeta[]
}

export type InteractiveRowMeta = {
	id: string
	title: string
	description?: string
}

export type InteractiveSectionMeta = {
	title?: string
	rows: InteractiveRowMeta[]
}

export type InteractiveButtonMeta = {
	type: "quick_reply" | "cta_url" | "cta_copy" | "single_select"
	id?: string
	text: string
	url?: string
	copyCode?: string
	sections?: InteractiveSectionMeta[]
}

export type InteractiveCardMeta = {
	headerMediaUrl?: string
	headerMediaType?: "image" | "video"
	title?: string
	body?: string
	footer?: string
	buttons: InteractiveButtonMeta[]
}

export type InteractiveMeta = {
	kind: "buttons" | "list" | "carousel"
	headerTitle?: string
	headerMediaUrl?: string
	headerMediaType?: string
	body: string
	footer?: string
	buttons?: InteractiveButtonMeta[]
	cards?: InteractiveCardMeta[]
}

export type MessageEdit = {
	content: string
	/** When this version was written, in milliseconds. */
	timestamp: number
}

/** Accepts only http:// or https:// URLs with a non-empty host. */
export function isSafeHttpUrl(raw: string | undefined | null): boolean {
	if (!raw) return false
	try {
		const parsed = new URL(raw.trim())
		return (parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.host.length > 0
	} catch {
		return false
	}
}

export type AITableRow = {
	cells: string[]
	isHeader?: boolean
}

export type AIImage = {
	url?: string
	mimeType?: string
	width?: number
	height?: number
	expiresAt?: number
	status?: string
	statusText?: string
	imagineType?: string
	failed?: boolean
}

export type AISource = {
	name?: string
	subtitle?: string
	url: string
}

export type AIBlock = {
	type: "markdown" | "code" | "table" | "latex" | "images" | "sources" | "status" | "divider" | string
	text?: string
	language?: string
	code?: string
	rows?: AITableRow[]
	latex?: string
	images?: AIImage[]
	sources?: AISource[]
	title?: string
	inProgress?: boolean
}

export type AIResponseMeta = {
	audioUrl?: string
	assistant: string
	responseId?: string
	streaming?: boolean
	final?: boolean
	versionTs?: number
	blocks: AIBlock[]
}

export type MessageExtra = {
	/** Versions before the current content, oldest first. */
	edits?: MessageEdit[]
	editedAt?: number
	poll?: PollMeta
	location?: LocationMeta
	contact?: ContactMeta
	viewOnce?: ViewOnceMeta
	gif?: boolean
	linkPreview?: LinkPreviewMeta
	mentions?: string[]
	mentionNames?: Record<string, string>
	/** Sent inside a chat with a disappearing timer. We keep the message either way. */
	disappearing?: DisappearingMeta
	/** The message answers a status (story). */
	statusReply?: StatusReplyMeta
	/** Audio clip attached to a WhatsApp sound sticker. */
	stickerAudioUrl?: string
	stickerAudioDuration?: number
	album?: AlbumMeta
	interactive?: InteractiveMeta
	ai?: AIResponseMeta
}

export type DisappearingMeta = {
	/** Chat timer when the message was sent. */
	seconds: number
	/** Unix ms when WhatsApp removes it on phones. */
	expiresAt: number
}

export type StatusReplyMeta = {
	statusId: string
	/** JID that posted the status. */
	sender: string
	type: "text" | "image" | "video" | "audio"
	content?: string
	mediaUrl?: string
}

export type MessageReceipt = {
	messageId: string
	chatId: string
	jid: string
	/** Unix ms; 0 when the member has not been reported as having the message. */
	deliveredAt: number
	/** Unix ms; 0 when the member has not read it. */
	readAt: number
}

export type MessageReceipts = {
	receipts: MessageReceipt[]
	/** Members besides us the message went to (the contact, in a private chat). */
	total: number
	recipients: string[]
}

export type Message = {
	id: string
	chatId: string
	from: string
	to: string
	content: string
	timestamp: number
	status: string
	type: string
	mediaUrl?: string
	isAutomatic?: boolean
	senderName?: string
	replyToId?: string
	forwarded?: boolean
	reactions?: ReactionEntry[]
	extra?: MessageExtra
	starred?: boolean
	/** Unix ms; the sender deleted the message for everyone. We keep it. */
	revokedAt?: number
}

/** A starred message as listed by /starred. */
export type StarredMessage = Message & {
	chatName?: string
	/** Unix ms; the paging cursor. */
	starredAt?: number
}

/** An active in-chat pinned message. */
export type ChatPin = {
	messageId: string
	/** JID, or "me". */
	pinnedBy: string
	pinnedAt: number
	/** Unix ms. */
	expiresAt: number
	/** Absent when the pinned message is not stored. */
	message?: Message
}

export type PinDuration = 86400 | 604800 | 2592000
export type DisappearingSeconds = 0 | 86400 | 604800 | 7776000

export type Chat = {
	id: string
	name: string
	avatar: string
	lastMsg: string
	lastTime: number
	lastMessageId: string
	lastMessageStatus: string
	lastMessageFromMe: boolean
	unread: number
	isActive: boolean
	isGroup: boolean
	archived: boolean
	pinnedAt: number | null
	muteMode: "off" | "until" | "forever"
	mutedUntil: number | null
	/** Disappearing-messages timer of the chat; 0 or absent = off. */
	disappearingSecs?: number
	/** Community this group belongs to; absent for a standalone group. */
	communityJid?: string
	communityName?: string
	/** The community's announcement group. */
	isAnnouncement?: boolean
	/** Only admins may post here and this account is not one. */
	readOnly?: boolean
	/** Bot assistant kind provided by the backend ("muse", "meta_ai", "other"); absent for normal chats. */
	bot?: string
}

/** Floating assistant shortcut returned by GET /api/bots (no hardcoded JIDs in clients). */
export type BotShortcut = {
	jid: string
	kind: string
	name: string
	avatar?: string
	hasChat: boolean
	version?: number
}

export type ApprovalOption = {
	kind: string
	labelText: string
	alwaysScope?: string
}

export type ApprovalRow = {
	label: string
	value: string
}

export type ApprovalLink = {
	label?: string
	url: string
}

export type ApprovalAttachment = {
	kind?: string
	fileName?: string
	sizeBytes?: number
}

export type ApprovalPreviewBlock = {
	type: string
	label?: string
	text?: string
	rows?: ApprovalRow[]
	items?: string[]
	links?: ApprovalLink[]
	attachments?: ApprovalAttachment[]
}

export type BotApproval = {
	approvalId: string
	chatId: string
	threadId?: string
	state: string
	decision?: string
	outcomeLabel?: string
	error?: string
	isExclusive?: boolean
	requestedAtMs?: number
	expiresAtMs?: number
	editableMessageAvailable?: boolean
	messageRevision: number
	payloadType?: string
	presentationKind?: string
	title?: string
	question?: string
	purposeSummary?: string
	summaryTitle?: string
	reviewText?: string
	permissionCaption?: string
	attentionLabel?: string
	attentionMode?: string
	richExplanation?: string
	scopeSummary?: string
	footer?: string
	iconKey?: string
	host?: string
	method?: string
	policySubject?: string
	payloadPreview?: string
	detailRows?: ApprovalRow[]
	previewBlocks?: ApprovalPreviewBlock[]
	options: ApprovalOption[]
	denyOnly?: boolean
	denyOnlyReason?: string
}

export type ApprovalDecisionRequest = {
	decision: string
	alwaysScope?: string
	messageRevision?: number
}

/**
 * API responses can come from an older database where nullable chat columns
 * were serialized as JSON null. Keep that legacy data at the API boundary so
 * UI components can safely treat chat fields as non-nullable.
 */
export function normalizeChat(raw: Partial<Chat> | null | undefined): Chat {
	const value = raw ?? {}
	const pinnedAt = value.pinnedAt == null ? null : Number(value.pinnedAt)
	const mutedUntil = value.mutedUntil == null ? null : Number(value.mutedUntil)
	return {
		id: typeof value.id === "string" ? value.id : String(value.id ?? ""),
		name: typeof value.name === "string" ? value.name : "",
		avatar: typeof value.avatar === "string" ? value.avatar : "",
		lastMsg: typeof value.lastMsg === "string" ? value.lastMsg : "",
		lastTime: Number.isFinite(Number(value.lastTime)) ? Number(value.lastTime) : 0,
		lastMessageId: typeof value.lastMessageId === "string" ? value.lastMessageId : "",
		lastMessageStatus: typeof value.lastMessageStatus === "string" ? value.lastMessageStatus : "",
		lastMessageFromMe: Boolean(value.lastMessageFromMe),
		unread: Number.isFinite(Number(value.unread)) ? Number(value.unread) : 0,
		isActive: Boolean(value.isActive),
		isGroup: Boolean(value.isGroup),
		archived: Boolean(value.archived),
		pinnedAt: pinnedAt != null && Number.isFinite(pinnedAt) ? pinnedAt : null,
		muteMode: value.muteMode === "until" || value.muteMode === "forever" ? value.muteMode : "off",
		mutedUntil: mutedUntil != null && Number.isFinite(mutedUntil) ? mutedUntil : null,
		disappearingSecs: Number.isFinite(Number(value.disappearingSecs)) ? Number(value.disappearingSecs) : 0,
		communityJid: value.communityJid || undefined,
		communityName: value.communityName || undefined,
		isAnnouncement: Boolean(value.isAnnouncement),
		readOnly: Boolean(value.readOnly),
		bot: typeof value.bot === "string" && value.bot ? value.bot : undefined,
	}
}

export type ChatState = Pick<Chat, "archived" | "pinnedAt" | "muteMode" | "mutedUntil"> & {
	chatId: string
}

export type HistorySyncError = {
	chatId?: string
	message: string
}

export type HistorySyncState = "idle" | "running" | "cancelling" | "completed" | "partial" | "cancelled" | "interrupted" | "failed"

/** How far back a history sync goes. Empty = 50 older messages per chat. */
export type HistorySyncRequest = {
	/** Cap on older messages added per chat; 0 = no cap. */
	perChat?: number
	/** Only go back this many days; 0 = no limit. */
	sinceDays?: number
	/** Everything the phone will give, retrying chats found to be at their start. */
	all?: boolean
	/** Also ask again for chats an earlier sync found to be at their start (or that never answered). */
	retryFinished?: boolean
	/** Continue the stopped or interrupted sync instead of starting one; the rest is ignored. */
	resume?: boolean
}

export type HistorySyncCurrent = {
	chatId: string
	name: string
	added: number
	phase: "importing" | "asking-phone" | string
}

export type HistorySyncStatus = {
	state: HistorySyncState
	pendingChats: number
	pendingMessages: number
	chatsTotal: number
	chatsProcessed: number
	messagesAdded: number
	errors: HistorySyncError[]
	startedAt: number | null
	finishedAt: number | null
	lastRunAt: number | null
	chatsWithNew: number
	chatsExhausted: number
	chatsSkipped: number
	timeouts: number
	current: HistorySyncCurrent[]
	/** Chats the next sync skips unless asked to retry them. */
	chatsFinished: number
	/** Stopped or interrupted with chats left: "resume" continues where it left off. */
	resumable: boolean
	/** How long the sync actually ran, not counting the time it was stopped. */
	elapsedMs: number
	/** Rough time left; null until there is enough to go on. */
	etaMs: number | null
}

/** How big the account's two SQLite databases are; null when not known (media kept in S3). */
export interface BackupStatus {
	running: boolean
	account?: string
	accountIndex?: number
	accountCount?: number
	/** Progress of the whole run, 0 to 100. */
	percent?: number
	stage?: string
	item?: string
	done: number
	total: number
	startedAt?: number
	finishedAt?: number
	summary?: string
	error?: string
}

export interface BackupEntry {
	account: string
	id: string
	/** Unix milliseconds. */
	createdAt: number
}

export type StorageUsage = {
	/** The message database: chats, messages and staged history. */
	chatBytes: number | null
	/** The database holding the media files. */
	mediaBytes: number | null
}

export type HistoryMediaKind = "image" | "sticker" | "audio" | "video" | "document"

export type HistoryMediaState = "idle" | "running" | "cancelling" | "completed" | "partial" | "cancelled" | "interrupted" | "failed"

export type HistoryMediaRequest = {
	/** The kinds of media to download. */
	types?: HistoryMediaKind[]
	/** Also try media an earlier download found to be gone. */
	retryUnavailable?: boolean
	/** Ask the phone to upload media again when WhatsApp's servers no longer have it. */
	askPhone?: boolean
	/** Continue the stopped or interrupted download instead of starting one; the rest is ignored. */
	resume?: boolean
}

export type HistoryMediaStatus = {
	state: HistoryMediaState
	/** Everything the download has to do: done + unavailable + failed + remaining. */
	total: number
	done: number
	remaining: number
	/** Gone from WhatsApp's servers. */
	unavailable: number
	/** Of `done`, how many the phone uploaded again after the servers had lost them. */
	recovered: number
	/** Gone from the servers, and the phone does not have them either. */
	missing: number
	/** Could not be downloaded (try again with a new download). */
	failed: number
	bytes: number
	errors: HistorySyncError[]
	startedAt: number | null
	finishedAt: number | null
	options: { types: HistoryMediaKind[]; retryUnavailable: boolean; askPhone: boolean }
	/** Per kind, the media a new download could still fetch from WhatsApp's servers. */
	available: Partial<Record<HistoryMediaKind, number>>
	/** Per kind, media the servers no longer have, that only the phone can give back. */
	expired: Partial<Record<HistoryMediaKind, number>>
	/** Files being downloaded right now. */
	current: number
	resumable: boolean
	elapsedMs: number
	etaMs: number | null
}

const HISTORY_MEDIA_STATES: HistoryMediaState[] = ["idle", "running", "cancelling", "completed", "partial", "cancelled", "interrupted", "failed"]

export function normalizeHistoryMediaStatus(raw: Partial<HistoryMediaStatus> | null | undefined): HistoryMediaStatus {
	const value = raw ?? {}
	const state = HISTORY_MEDIA_STATES.includes(value.state as HistoryMediaState) ? value.state as HistoryMediaState : "idle"
	const errors = Array.isArray(value.errors)
		? value.errors.filter((error): error is HistorySyncError => Boolean(error) && typeof error === "object")
			.map((error) => ({
				chatId: typeof error.chatId === "string" ? error.chatId : undefined,
				message: typeof error.message === "string" ? error.message : "Unknown media download error",
			}))
		: []
	const options = value.options ?? { types: [], retryUnavailable: false, askPhone: false }
	return {
		state,
		total: Number(value.total) || 0,
		done: Number(value.done) || 0,
		remaining: Number(value.remaining) || 0,
		unavailable: Number(value.unavailable) || 0,
		recovered: Number(value.recovered) || 0,
		missing: Number(value.missing) || 0,
		failed: Number(value.failed) || 0,
		bytes: Number(value.bytes) || 0,
		errors,
		startedAt: value.startedAt == null ? null : Number(value.startedAt),
		finishedAt: value.finishedAt == null ? null : Number(value.finishedAt),
		options: { types: Array.isArray(options.types) ? options.types : [], retryUnavailable: options.retryUnavailable === true, askPhone: options.askPhone === true },
		available: value.available && typeof value.available === "object" ? value.available : {},
		expired: value.expired && typeof value.expired === "object" ? value.expired : {},
		current: Number(value.current) || 0,
		resumable: value.resumable === true,
		elapsedMs: Number(value.elapsedMs) || 0,
		etaMs: value.etaMs == null ? null : Number(value.etaMs),
	}
}

export function normalizeHistorySyncStatus(raw: Partial<HistorySyncStatus> | null | undefined): HistorySyncStatus {
	const value = raw ?? {}
	const states: HistorySyncState[] = ["idle", "running", "cancelling", "completed", "partial", "cancelled", "interrupted", "failed"]
	const state = states.includes(value.state as HistorySyncState) ? value.state as HistorySyncState : "idle"
	const errors = Array.isArray(value.errors)
		? value.errors.filter((error): error is HistorySyncError => Boolean(error) && typeof error === "object")
			.map((error) => ({
				chatId: typeof error.chatId === "string" ? error.chatId : undefined,
				message: typeof error.message === "string" ? error.message : "Unknown history sync error",
			}))
		: []
	const current = Array.isArray(value.current)
		? value.current.filter((c): c is HistorySyncCurrent => Boolean(c) && typeof c === "object" && typeof c.chatId === "string")
			.map((c) => ({ chatId: c.chatId, name: typeof c.name === "string" ? c.name : "", added: Number(c.added) || 0, phase: String(c.phase ?? "") }))
		: []
	return {
		state,
		pendingChats: Number(value.pendingChats) || 0,
		pendingMessages: Number(value.pendingMessages) || 0,
		chatsTotal: Number(value.chatsTotal) || 0,
		chatsProcessed: Number(value.chatsProcessed) || 0,
		messagesAdded: Number(value.messagesAdded) || 0,
		errors,
		startedAt: value.startedAt == null ? null : Number(value.startedAt),
		finishedAt: value.finishedAt == null ? null : Number(value.finishedAt),
		lastRunAt: value.lastRunAt == null ? null : Number(value.lastRunAt),
		chatsWithNew: Number(value.chatsWithNew) || 0,
		chatsExhausted: Number(value.chatsExhausted) || 0,
		chatsSkipped: Number(value.chatsSkipped) || 0,
		timeouts: Number(value.timeouts) || 0,
		current,
		chatsFinished: Number(value.chatsFinished) || 0,
		resumable: value.resumable === true,
		elapsedMs: Number(value.elapsedMs) || 0,
		etaMs: value.etaMs == null ? null : Number(value.etaMs),
	}
}

export type Contact = {
	id: string
	name: string
	jid: string
	avatar: string
}

export type GroupParticipantInfo = {
	jid: string
	name?: string
	isAdmin: boolean
	isSuperAdmin?: boolean
}

export type MentionBot = {
	jid: string
	name: string
	bot: string
}

export type GroupCache = {
	jid: string
	name: string
	description?: string
	owner?: string
	locked: boolean
	announce: boolean
	joinApproval: boolean
	memberAddMode?: string
	ownRole: string
	participantCount: number
	participants: GroupParticipantInfo[]
	mentionBots?: MentionBot[]
	updatedAt: number
	isCommunity?: boolean
	isAnnouncement?: boolean
	communityJid?: string
}

export type NamedMember = {
	jid: string
	name?: string
}

export type CommunityGroup = {
	jid: string
	name: string
	isAnnouncement: boolean
	/** Whether this account is in the group. */
	joined: boolean
	readOnly: boolean
	participantCount?: number
}

export type Community = {
	jid: string
	name: string
	description?: string
	avatar?: string
	ownRole: string
	announcementJid: string
	groups: CommunityGroup[]
}

export type GroupPreview = {
	jid: string
	name: string
	participantCount: number
	description?: string
}

export type StatusEntry = {
	id: string
	sender: string
	senderName?: string
	content?: string
	mediaUrl?: string
	type: string
	timestamp: number
	expiresAt: number
	viewed: boolean
}

export type StatusGroup = {
	sender: string
	name?: string
	avatar?: string
	allViewed: boolean
	statuses: StatusEntry[]
	latestTime: number
}

export type UpdateGroupChanges = {
	name?: string
	description?: string
	locked?: boolean
	announce?: boolean
	joinApproval?: boolean
	memberAddMode?: string
}

export type Trigger = {
        id: string
        name: string
        pattern: string
        script: string
        priority: number
        is_active: boolean
        description?: string
        created_at?: string
        updated_at?: string
}

export type CronJob = {
        id: string
        name: string
        schedule: string
        script: string
        is_active: boolean
        description?: string
        created_at?: string
        updated_at?: string
}

export type Webhook = {
        id: string
        name: string
        path: string
        script: string
        secret?: string
        is_active: boolean
        description?: string
        created_at?: string
        updated_at?: string
}

export type WebhookLog = {
        id: string
        webhook_id: string
        webhook_path: string
        source_ip: string
        method: string
        headers: string
        body: string
        query_params: string
        status_code: number
        created_at: number
}

export type CallStatus =
        | "preparing"
        | "initiating"
        | "ringing"
        | "connecting"
        | "connected"
        | "ending"
        | "ended"
        | "rejected"
        | "missed"
        | "busy"
        | "failed"
        | "interrupted"

export type CallType = "audio" | "video" | "group_audio" | "group_video"
export type CallDirection = "incoming" | "outgoing"
export type CallSource = "ui" | "external_api" | "incoming"
export type MediaMode = "live" | "tts" | "audio_file"

export type CallState = {
        id: string
        status: CallStatus
        type: CallType
        direction: CallDirection
        source: CallSource
        media_mode: MediaMode
        target: string
        group_jid?: string
        participants?: string[]
        started_at: number
        answered_at?: number | null
        video_enabled: boolean
        remote_video_enabled: boolean
}

export type CallLog = {
        id: string
        meow_call_id: string
        direction: CallDirection
        call_type: CallType
        target: string
        group_jid?: string
        participants?: string[]
        source: CallSource
        media_mode: MediaMode
        status: CallStatus
        error_message?: string
        api_key_id?: string
        started_at: number
        answered_at?: number | null
        ended_at?: number | null
        duration_ms?: number | null
        created_at: number
        /** The chat the other side lives under (what the avatar route takes). */
        peer_id?: string
        /** Name to show for the other side; empty when none is known. */
        peer_name?: string
}

export type CallHistoryResponse = {
        logs: CallLog[]
}

export type CallHistoryFilter = {
        limit?: number
        before?: number
        direction?: string
        type?: string
        status?: string
        target?: string
}

export type SettingsMap = Record<string, string>

export type SettingsResponse = SettingsMap & {
        hasGeminiKey?: boolean
        hasFishKey?: boolean
        hasAiKey?: boolean
}

class ApiClient {	private baseUrl: string

	constructor(baseUrl?: string) {
		this.baseUrl = baseUrl || getApiBase()
	}

	setBaseUrl(url: string) {
		this.baseUrl = url
	}

	mediaURL(value: string | undefined): string | undefined {
		if (!value) return undefined
		if (value.startsWith("http://") || value.startsWith("https://")) return value
		if (value === "/api" || value.startsWith("/api/")) {
			return this.baseUrl.replace(/\/api\/?$/, "") + value
		}
		return this.baseUrl + (value.startsWith("/") ? value : `/${value}`)
	}

	private async request<T>(
		endpoint: string,
		options?: RequestInit
	): Promise<T> {
		const response = await fetch(`${this.baseUrl}${endpoint}`, {
			headers: {
				"Content-Type": "application/json",
				...options?.headers,
			},
			...options,
		})

		if (!response.ok) {
			const error = await response.json().catch(() => ({
				error: response.statusText,
			}))
			throw new Error(error.error || "Request failed")
		}

		return response.json()
	}

	async getChats(): Promise<Chat[]> {
		const raw = await this.request<unknown[]>("/chats")
		return (Array.isArray(raw) ? raw : [])
			.map((chat) => normalizeChat(chat as Partial<Chat>))
			.filter((chat) => chat.id.length > 0)
	}

	async getBots(): Promise<BotShortcut[]> {
		const raw = await this.request<unknown[]>("/bots")
		return (Array.isArray(raw) ? raw : [])
			.filter((b): b is BotShortcut => Boolean(b && typeof b === "object" && typeof (b as BotShortcut).jid === "string" && (b as BotShortcut).jid.length > 0))
	}

	async getApprovals(): Promise<BotApproval[]> {
		const raw = await this.request<unknown[]>("/approvals")
		return (Array.isArray(raw) ? raw : []).filter(
			(a): a is BotApproval =>
				Boolean(
					a &&
						typeof a === "object" &&
						typeof (a as BotApproval).approvalId === "string" &&
						(a as BotApproval).approvalId.length > 0,
				),
		)
	}

	async decideApproval(approvalId: string, body: ApprovalDecisionRequest): Promise<void> {
		await this.request<unknown>(`/approvals/${encodeURIComponent(approvalId)}/decide`, {
			method: "POST",
			body: JSON.stringify(body),
		})
	}

	/** `cleared` is false when read receipts are off and the chat was left unread. */
	async markAsRead(chatId: string): Promise<{ status: string; cleared?: boolean }> {
		return this.request<{ status: string; cleared?: boolean }>(`/chats/${chatId}/read`, {
			method: "POST",
		})
	}

	async pinChat(chatId: string, pinned: boolean): Promise<ChatState> {
		return this.request<ChatState>(`/chats/${encodeURIComponent(chatId)}/pin`, {
			method: "POST",
			body: JSON.stringify({ pinned }),
		})
	}

	async archiveChat(chatId: string, archived: boolean): Promise<ChatState> {
		return this.request<ChatState>(`/chats/${encodeURIComponent(chatId)}/archive`, {
			method: "POST",
			body: JSON.stringify({ archived }),
		})
	}

	async muteChat(chatId: string, mode: "off" | "8h" | "1w" | "forever"): Promise<ChatState> {
		return this.request<ChatState>(`/chats/${encodeURIComponent(chatId)}/mute`, {
			method: "POST",
			body: JSON.stringify({ mode }),
		})
	}

	async getHistorySyncStatus(): Promise<HistorySyncStatus> {
		const raw = await this.request<unknown>("/history-sync/status")
		return normalizeHistorySyncStatus(raw as Partial<HistorySyncStatus>)
	}

	async startHistorySync(request: HistorySyncRequest = {}): Promise<HistorySyncStatus> {
		const raw = await this.request<unknown>("/history-sync", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify(request),
		})
		return normalizeHistorySyncStatus(raw as Partial<HistorySyncStatus>)
	}

	async resumeHistorySync(): Promise<HistorySyncStatus> {
		return this.startHistorySync({ resume: true })
	}

	async cancelHistorySync(): Promise<HistorySyncStatus> {
		const raw = await this.request<unknown>("/history-sync/cancel", { method: "POST" })
		return normalizeHistorySyncStatus(raw as Partial<HistorySyncStatus>)
	}

	async getStorageUsage(): Promise<StorageUsage> {
		const raw = await this.request<Partial<StorageUsage>>("/storage/usage")
		return {
			chatBytes: raw.chatBytes == null ? null : Number(raw.chatBytes),
			mediaBytes: raw.mediaBytes == null ? null : Number(raw.mediaBytes),
		}
	}

	async startBackup(target: string, keep: number): Promise<void> {
		await this.request<unknown>("/backup/run", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ target, keep }),
		})
	}

	async getBackupStatus(): Promise<BackupStatus> {
		return this.request<BackupStatus>("/backup/status")
	}

	/** Merges one backup into the running app's data; nothing already there is replaced. */
	async startRestore(target: string, account: string, id: string): Promise<void> {
		await this.request<unknown>("/backup/restore", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ target, account, id }),
		})
	}

	async getRestoreStatus(): Promise<BackupStatus> {
		return this.request<BackupStatus>("/backup/restore/status")
	}

	async listBackups(target: string): Promise<BackupEntry[]> {
		return this.request<BackupEntry[]>(`/backup/list?target=${encodeURIComponent(target)}`)
	}

	async getHistoryMediaStatus(): Promise<HistoryMediaStatus> {
		const raw = await this.request<unknown>("/history-media/status")
		return normalizeHistoryMediaStatus(raw as Partial<HistoryMediaStatus>)
	}

	async startHistoryMedia(request: HistoryMediaRequest): Promise<HistoryMediaStatus> {
		const raw = await this.request<unknown>("/history-media", {
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify(request),
		})
		return normalizeHistoryMediaStatus(raw as Partial<HistoryMediaStatus>)
	}

	async cancelHistoryMedia(): Promise<HistoryMediaStatus> {
		const raw = await this.request<unknown>("/history-media/cancel", { method: "POST" })
		return normalizeHistoryMediaStatus(raw as Partial<HistoryMediaStatus>)
	}

	async getMessages(chatId: string, limit = 100, before?: number, after?: number): Promise<Message[]> {
		let url = `/chats/${chatId}/messages?limit=${limit}`
		if (before) {
			url += `&before=${before}`
		}
		if (after) {
			url += `&after=${after}`
		}
		return this.request<Message[]>(url)
	}

	async searchMessages(chatId: string, query: string, limit = 50): Promise<Message[]> {
		return this.request<Message[]>(`/chats/${chatId}/search?q=${encodeURIComponent(query)}&limit=${limit}`)
	}

	async getMessageContext(chatId: string, messageId: string, limit = 50): Promise<Message[]> {
		return this.request<Message[]>(`/chats/${chatId}/messages/${messageId}/context?limit=${limit}`)
	}

	async getContacts(): Promise<Contact[]> {
		return this.request<Contact[]>("/contacts")
	}

	async getFavorites(): Promise<Array<{ id: string; mediaUrl: string; isAnimated: boolean; audioUrl?: string }>> {
		return this.request<any[]>("/stickers/favorites")
	}

	async favoriteSticker(messageId: string, mediaUrl: string, isAnimated: boolean, audioUrl?: string): Promise<{ status: string }> {
		return this.request<{ status: string }>("/stickers/favorite", {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				messageId,
				mediaUrl,
				isAnimated,
				...(audioUrl ? { audioUrl } : {}),
			}),
		})
	}

	async deleteFavorite(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/stickers/favorites/${id}`, {
			method: "DELETE",
		})
	}

	async sendSticker(target: string, mediaUrl: string, isAnimated: boolean, audioUrl?: string): Promise<{ status: string; id: string }> {
		return this.request<{ status: string; id: string }>("/send-sticker", {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				target,
				mediaUrl,
				isAnimated,
				...(audioUrl ? { audioUrl } : {}),
			}),
		})
	}

	async deleteMessage(chatId: string, id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${id}/delete`, {
			method: "POST",
		})
	}

	async editMessage(chatId: string, id: string, content: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${id}/edit`, {
			method: "POST",
			body: JSON.stringify({ content }),
		})
	}

	async replyMessage(chatId: string, id: string, content: string, mentions: string[] = []): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${id}/reply`, {
			method: "POST",
			body: JSON.stringify({ content, mentions }),
		})
	}

	async starMessage(chatId: string, id: string, starred: boolean): Promise<{ status: string; starred: boolean }> {
		return this.request<{ status: string; starred: boolean }>(`/chats/${chatId}/messages/${id}/star`, {
			method: "POST",
			body: JSON.stringify({ starred }),
		})
	}

	/** Starred messages, newest-starred first; pass the last `starredAt` as `before` to page. */
	async getStarred(options: { chatId?: string; limit?: number; before?: number } = {}): Promise<StarredMessage[]> {
		const params = new URLSearchParams({ limit: String(options.limit ?? 100) })
		if (options.chatId) params.set("chatId", options.chatId)
		if (options.before) params.set("before", String(options.before))
		return this.request<StarredMessage[]>(`/starred?${params}`)
	}

	/** Pin a message to its chat for `duration` seconds, or unpin it. */
	async pinMessage(chatId: string, id: string, pinned: boolean, duration: PinDuration = 604800): Promise<{ status: string; pinned: boolean }> {
		return this.request<{ status: string; pinned: boolean }>(`/chats/${chatId}/messages/${id}/pin`, {
			method: "POST",
			body: JSON.stringify(pinned ? { pinned, duration } : { pinned }),
		})
	}

	async getChatPins(chatId: string): Promise<ChatPin[]> {
		return this.request<ChatPin[]>(`/chats/${chatId}/pins`)
	}

	async setDisappearing(chatId: string, seconds: DisappearingSeconds): Promise<{ status: string; seconds: number }> {
		return this.request<{ status: string; seconds: number }>(`/chats/${chatId}/disappearing`, {
			method: "POST",
			body: JSON.stringify({ seconds }),
		})
	}

	async getMessageReceipts(chatId: string, id: string): Promise<MessageReceipts> {
		return this.request<MessageReceipts>(`/chats/${chatId}/messages/${id}/receipts`)
	}

	/** Go online and subscribe to a chat's presence so typing events arrive. */
	async subscribeChatPresence(chatId: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/presence-subscribe`, { method: "POST" })
	}

	/** React to a message; an empty emoji removes the reaction. */
	async reactToMessage(chatId: string, id: string, emoji: string, from?: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${id}/react`, {
			method: "POST",
			body: JSON.stringify({ emoji, from: from || "" }),
		})
	}

	/** Forward a message to other chats. */
	async forwardMessage(chatId: string, id: string, targets: string[]): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${id}/forward`, {
			method: "POST",
			body: JSON.stringify({ targets }),
		})
	}

	/** Create a poll in a chat. */
	async sendPoll(chatId: string, question: string, options: string[], multiSelect = false): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/poll`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				question,
				options,
				multiSelect,
			}),
		})
	}

	/** Vote on a poll; an empty options array retracts the vote. */
	async sendPollVote(chatId: string, messageId: string, options: string[]): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/chats/${chatId}/messages/${messageId}/vote`, {
			method: "POST",
			body: JSON.stringify({ options }),
		})
	}

	/** Share a static or live location. */
	async sendLocation(
		chatId: string,
		latitude: number,
		longitude: number,
		name = "",
		address = "",
		live = false,
		caption = ""
	): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/location`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				latitude,
				longitude,
				name,
				address,
				live,
				caption,
			}),
		})
	}

	/** Share a contact card. */
	async sendContact(chatId: string, displayName: string, phone: string, vcard = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/contact`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				displayName,
				phone,
				vcard,
			}),
		})
	}

	async sendButtons(chatId: string, body: string, buttons: Array<{ id?: string; text: string }>, footer = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/buttons`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				buttons,
			}),
		})
	}

	async sendCTAURL(chatId: string, body: string, text: string, url: string, footer = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/cta-url`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				text,
				url,
			}),
		})
	}

	async sendCTACopy(chatId: string, body: string, text: string, copyCode: string, footer = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/cta-copy`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				text,
				copyCode,
			}),
		})
	}

	async sendCTA(chatId: string, body: string, buttons: Array<{ type: "cta_url" | "cta_copy"; text: string; url?: string; copyCode?: string }>, footer = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/cta`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				buttons,
			}),
		})
	}

	async sendList(chatId: string, body: string, buttonText: string, sections: InteractiveSectionMeta[], footer = ""): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/list`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				buttonText,
				sections,
			}),
		})
	}

	async sendCarousel(
		chatId: string,
		body: string,
		cards: Array<{
			title?: string
			body?: string
			footer?: string
			mediaUrl?: string
			mediaType?: "image" | "video"
			buttons: Array<{ type: "quick_reply" | "cta_url" | "cta_copy"; id?: string; text: string; url?: string; copyCode?: string }>
		}>,
		footer = ""
	): Promise<{ status: string; id?: string }> {
		return this.request<{ status: string; id?: string }>(`/chats/${chatId}/carousel`, {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				body,
				footer,
				cards,
			}),
		})
	}

	async sendAlbum(chatId: string, files: File[], caption = ""): Promise<{ status: string; id?: string }> {
		const formData = new FormData()
		formData.append("secret", import.meta.env.VITE_API_SECRET || "default-secret")
		if (caption) formData.append("caption", caption)
		for (const f of files) {
			formData.append("files", f)
		}
		const res = await fetch(`${this.baseUrl}/chats/${chatId}/album`, {
			method: "POST",
			body: formData,
		})
		if (!res.ok) {
			const text = await res.text()
			throw new Error(text || `Failed to send album (${res.status})`)
		}
		return res.json()
	}

	// --- Group management ---

	/** Fetch the cached group snapshot (server-refreshed on miss). */
	async getGroup(groupId: string): Promise<GroupCache> {
		return this.request<GroupCache>(`/groups/${groupId}`)
	}

	/** Patch group name/description/settings; returns the refreshed snapshot. */
	async updateGroup(groupId: string, changes: UpdateGroupChanges): Promise<GroupCache> {
		return this.request<GroupCache>(`/groups/${groupId}`, {
			method: "PATCH",
			body: JSON.stringify(changes),
		})
	}

	/** add | remove | promote | demote participants. */
	async updateGroupParticipants(groupId: string, action: string, jids: string[]): Promise<GroupCache> {
		return this.request<GroupCache>(`/groups/${groupId}/participants`, {
			method: "POST",
			body: JSON.stringify({ action, jids }),
		})
	}

	/** Fetch the invite link, optionally revoking the previous one. */
	async getGroupInviteLink(groupId: string, reset = false): Promise<{ status: string; link: string }> {
		return this.request<{ status: string; link: string }>(`/groups/${groupId}/invite-link${reset ? "?reset=true" : ""}`)
	}

	/** Peek at a group via invite link without joining. */
	async previewGroupLink(url: string): Promise<GroupPreview> {
		return this.request<GroupPreview>(`/groups/preview?url=${encodeURIComponent(url)}`)
	}

	/** Join a group via invite link; returns the group JID. */
	async joinGroupWithLink(url: string): Promise<{ status: string; jid: string }> {
		return this.request<{ status: string; jid: string }>("/groups/join", {
			method: "POST",
			body: JSON.stringify({ url }),
		})
	}

	/** Create a group and return its snapshot. */
	async createGroup(name: string, participants: string[]): Promise<{ status: string; group: GroupCache }> {
		return this.request<{ status: string; group: GroupCache }>("/groups/create", {
			method: "POST",
			body: JSON.stringify({ name, participants }),
		})
	}

	/** People waiting for an admin to let them into the group. */
	async getJoinRequests(groupId: string): Promise<NamedMember[]> {
		return this.request<NamedMember[]>(`/groups/${groupId}/join-requests`)
	}

	async answerJoinRequests(groupId: string, action: "approve" | "reject", jids: string[]): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/groups/${groupId}/join-requests`, {
			method: "POST",
			body: JSON.stringify({ action, jids }),
		})
	}

	// --- Communities ---

	/** Create a community; `warnings` lists the parts that did not work. */
	async createCommunity(name: string, description: string, groups: string[]): Promise<{ community: Community | null; warnings: string[] }> {
		return this.request<{ community: Community | null; warnings: string[] }>("/communities", {
			method: "POST",
			body: JSON.stringify({ name, description, groups }),
		})
	}

	/** A community with all its groups, including the ones not joined. */
	async getCommunity(id: string): Promise<Community> {
		return this.request<Community>(`/communities/${id}`)
	}

	async getCommunityParticipants(id: string): Promise<NamedMember[]> {
		return this.request<NamedMember[]>(`/communities/${id}/participants`)
	}

	/** Add an existing group to the community, or create a new one in it. */
	async addCommunityGroup(id: string, group: { jid: string } | { name: string; participants: string[] }): Promise<Community> {
		return this.request<Community>(`/communities/${id}/groups`, {
			method: "POST",
			body: JSON.stringify(group),
		})
	}

	/** Take a group out of the community. The group itself remains. */
	async removeCommunityGroup(id: string, groupId: string): Promise<Community> {
		return this.request<Community>(`/communities/${id}/groups/${groupId}`, { method: "DELETE" })
	}

	/** Leave a group. */
	async leaveGroup(groupId: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/groups/${groupId}/leave`, { method: "POST" })
	}

	// --- Status (stories) ---

	/** List active statuses grouped per sender. */
	async listStatuses(): Promise<StatusGroup[]> {
		return this.request<StatusGroup[]>("/statuses")
	}

	/** Post a text status with a background color (ARGB). */
	async postStatusText(text: string, background = 0xff075e54): Promise<{ status: string; id: string }> {
		return this.request<{ status: string; id: string }>("/statuses/text", {
			method: "POST",
			body: JSON.stringify({ text, background }),
		})
	}

	/** Post an image/video status. */
	async postStatusMedia(file: File, type: "image" | "video", caption = ""): Promise<{ status: string; id: string }> {
		const formData = new FormData()
		formData.append("type", type)
		formData.append("caption", caption)
		formData.append("file", file)
		const response = await fetch(`${this.baseUrl}/statuses/media`, { method: "POST", body: formData })
		if (!response.ok) {
			const error = await response.json().catch(() => ({ error: response.statusText }))
			throw new Error(error.error || "Request failed")
		}
		return response.json()
	}

	/** Mark a status viewed (sends the read receipt). */
	/** Reply to a status; the message lands in the 1:1 chat with its poster. */
	async replyToStatus(id: string, text: string): Promise<{ status: string; id: string; chatId: string }> {
		return this.request<{ status: string; id: string; chatId: string }>(`/statuses/${id}/reply`, {
			method: "POST",
			body: JSON.stringify({ text }),
		})
	}

	async markStatusViewed(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/statuses/${id}/viewed`, { method: "POST" })
	}

	/** On-demand status media endpoint. */
	statusMediaURL(id: string): string {
		return `${this.baseUrl}/statuses/${encodeURIComponent(id)}/media`
	}

	// --- Channels (newsletters) ---

	/** List followed channels. */
	async listChannels(): Promise<Array<{
		jid: string
		name: string
		description?: string
		subscribers: number
		inviteCode?: string
		avatar?: string
		muted: boolean
		verified: boolean
	}>> {
		return this.request("/channels")
	}

	/** Peek at a channel via invite link without following. */
	async previewChannel(url: string): Promise<{
		jid: string
		name: string
		subscribers: number
		description?: string
	}> {
		return this.request(`/channels/preview?url=${encodeURIComponent(url)}`)
	}

	/** Follow a channel via invite link. */
	async followChannel(url: string): Promise<{ status: string }> {
		return this.request("/channels", { method: "POST", body: JSON.stringify({ url }) })
	}

	/** Unfollow a channel. */
	async unfollowChannel(jid: string): Promise<{ status: string }> {
		return this.request(`/channels/${jid}`, { method: "DELETE" })
	}

	/** Toggle channel notifications. */
	async setChannelMute(jid: string, muted: boolean): Promise<{ status: string }> {
		return this.request(`/channels/${jid}/mute`, { method: "POST", body: JSON.stringify({ muted }) })
	}

	/** Fetch the channel post feed. */
	async getChannelMessages(jid: string, count = 30, before?: number): Promise<Array<{
		id: string
		serverId: number
		type: string
		timestamp: number
		viewsCount: number
		reactions?: Record<string, number>
		content?: string
		mediaType?: string
	}>> {
		let url = `/channels/${jid}/messages?count=${count}`
		if (before) url += `&before=${before}`
		return this.request(url)
	}

	/** React to a channel post (empty emoji removes the reaction). */
	async reactChannelMessage(jid: string, serverId: number, messageId: string, emoji: string): Promise<{ status: string }> {
		return this.request(`/channels/${jid}/messages/${serverId}/react`, {
			method: "POST",
			body: JSON.stringify({ emoji, messageId }),
		})
	}

	/** Upload a new group photo (multipart "file"). */
	async setGroupPhoto(groupId: string, file: File): Promise<GroupCache> {
		const formData = new FormData()
		formData.append("file", file)
		const response = await fetch(`${this.baseUrl}/groups/${groupId}/photo`, {
			method: "POST",
			body: formData,
		})
		if (!response.ok) {
			const error = await response.json().catch(() => ({ error: response.statusText }))
			throw new Error(error.error || "Request failed")
		}
		return response.json()
	}

	async getStatus(): Promise<{ isLoggedIn: boolean }> {
		return this.request<{ isLoggedIn: boolean }>("/status")
	}

	async getQrCode(): Promise<{ code: string }> {
		return this.request<{ code: string }>("/qr-code")
	}

	async logout(): Promise<{ status: string }> {
		return this.request<{ status: string }>("/logout", {
			method: "POST",
		})
	}

	async getTriggers(): Promise<Trigger[]> {
		return this.request<Trigger[]>("/triggers")
	}

	async createTrigger(trigger: Partial<Trigger>): Promise<Trigger> {
		return this.request<Trigger>("/triggers", {
			method: "POST",
			body: JSON.stringify(trigger),
		})
	}

	async updateTrigger(id: string, trigger: Partial<Trigger>): Promise<Trigger> {
		return this.request<Trigger>(`/triggers/${id}`, {
			method: "PUT",
			body: JSON.stringify(trigger),
		})
	}

	async deleteTrigger(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/triggers/${id}`, {
			method: "DELETE",
		})
	}

	async deleteAllTriggers(): Promise<{ status: string }> {
		return this.request<{ status: string }>("/triggers", {
			method: "DELETE",
		})
	}

	async testTrigger(data: { pattern: string; script: string; message: string }): Promise<any> {
		return this.request<any>("/triggers/test", {
			method: "POST",
			body: JSON.stringify(data),
		})
	}

	async getCronJobs(): Promise<CronJob[]> {
		return this.request<CronJob[]>("/cron")
	}

	async createCronJob(job: Partial<CronJob>): Promise<CronJob> {
		return this.request<CronJob>("/cron", {
			method: "POST",
			body: JSON.stringify(job),
		})
	}

	async updateCronJob(id: string, job: Partial<CronJob>): Promise<CronJob> {
		return this.request<CronJob>(`/cron/${id}`, {
			method: "PUT",
			body: JSON.stringify(job),
		})
	}

	async deleteCronJob(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/cron/${id}`, {
			method: "DELETE",
		})
	}

	async deleteAllCronJobs(): Promise<{ status: string }> {
		return this.request<{ status: string }>("/cron", {
			method: "DELETE",
		})
	}

	async testCronJob(script: string): Promise<any> {
		return this.request<any>("/cron/test", {
			method: "POST",
			body: JSON.stringify({ script }),
		})
	}

	async getWebhooks(): Promise<Webhook[]> {
		return this.request<Webhook[]>("/webhooks")
	}

	async createWebhook(webhook: Partial<Webhook>): Promise<Webhook> {
		return this.request<Webhook>("/webhooks", {
			method: "POST",
			body: JSON.stringify(webhook),
		})
	}

	async updateWebhook(id: string, webhook: Partial<Webhook>): Promise<Webhook> {
		return this.request<Webhook>(`/webhooks/${id}`, {
			method: "PUT",
			body: JSON.stringify(webhook),
		})
	}

	async deleteWebhook(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/webhooks/${id}`, {
			method: "DELETE",
		})
	}

	async deleteAllWebhooks(): Promise<{ status: string }> {
		return this.request<{ status: string }>("/webhooks", {
			method: "DELETE",
		})
	}

	async testWebhook(data: { path: string; script: string; method: string; body: string }): Promise<any> {
		return this.request<any>("/webhooks/test", {
			method: "POST",
			body: JSON.stringify(data),
		})
	}

	async getWebhookLogs(params?: { webhook_id?: string; limit?: number; offset?: number }): Promise<{
		logs: WebhookLog[]; total: number; limit: number; offset: number
	}> {
		const query = new URLSearchParams()
		if (params?.webhook_id) query.set("webhook_id", params.webhook_id)
		if (params?.limit) query.set("limit", String(params.limit))
		if (params?.offset) query.set("offset", String(params.offset))
		const qs = query.toString()
		return this.request(`/webhooks/logs${qs ? "?" + qs : ""}`)
	}

	async deleteAllWebhookLogs(): Promise<void> {
		const response = await fetch(`${this.baseUrl}/webhooks/logs`, {
			method: "DELETE",
			headers: { "Content-Type": "application/json" },
		})
		if (!response.ok) throw new Error("Failed to clear logs")
	}

	async getDocs(): Promise<string> {
		const response = await fetch(`${this.baseUrl}/docs`)
		return response.text()
	}

	async chatAssistant(prompt: string, currentCode?: string, model?: string): Promise<{ answer: string }> {
		return this.request<{ answer: string }>("/ai/assistant", {
			method: "POST",
			body: JSON.stringify({ prompt, currentCode, model }),
		})
	}

	async sendMessage(target: string, message: string, mentions: string[] = [], options?: { noLinkPreview?: boolean }): Promise<{ status: string; id: string }> {
		return this.request<{ status: string; id: string }>("/send-message", {
			method: "POST",
			body: JSON.stringify({
				secret: import.meta.env.VITE_API_SECRET || "default-secret",
				target,
				message,
				mentions,
				...(options?.noLinkPreview ? { noLinkPreview: true } : {}),
			}),
		})
	}

	/** Preview card for a URL; null when nothing could be scraped (404). */
	async getLinkPreview(url: string): Promise<LinkPreviewMeta | null> {
		const response = await fetch(`${this.baseUrl}/link-preview?url=${encodeURIComponent(url)}`)
		if (response.status === 404) return null
		if (!response.ok) throw new Error("Link preview failed")
		return response.json()
	}

	async getChatMedia(chatId: string, limit = 30, before?: number): Promise<Message[]> {
		let url = `/chats/${chatId}/media?limit=${limit}`
		if (before) {
			url += `&before=${before}`
		}
		return this.request<Message[]>(url)
	}

	async getChatDocs(chatId: string, limit = 30, before?: number): Promise<Message[]> {
		let url = `/chats/${chatId}/docs?limit=${limit}`
		if (before) {
			url += `&before=${before}`
		}
		return this.request<Message[]>(url)
	}

	async getChatLinks(chatId: string, limit = 30, before?: number): Promise<Message[]> {
		let url = `/chats/${chatId}/links?limit=${limit}`
		if (before) {
			url += `&before=${before}`
		}
		return this.request<Message[]>(url)
	}

	async sendMedia(
		target: string,
		file: File,
		type: "image" | "video" | "document" | "audio" | "ptt" | "voice" | "gif",
		message: string = "",
		options?: { ptt?: boolean; seconds?: number; waveform?: string; viewOnce?: boolean }
	): Promise<{ status: string; id: string }> {
		const formData = new FormData()
		formData.append("secret", import.meta.env.VITE_API_SECRET || "default-secret")
		formData.append("target", target)
		formData.append("message", message)
		formData.append("type", type)
		formData.append("file", file)

		// Optional audio metadata (ptt/seconds/waveform) — only sent when provided,
		// so existing image/video/document callers behave exactly as before.
		if (options?.ptt !== undefined) {
			formData.append("ptt", String(options.ptt))
		}
		if (options?.seconds !== undefined) {
			formData.append("seconds", String(options.seconds))
		}
		if (options?.waveform) {
			formData.append("waveform", options.waveform)
		}
		if (options?.viewOnce) {
			formData.append("viewOnce", "true")
		}

		const response = await fetch(`${this.baseUrl}/send-media`, {
			method: "POST",
			body: formData,
		})

		if (!response.ok) {
			const error = await response.json().catch(() => ({
				error: response.statusText,
			}))
			throw new Error(error.error || "Request failed")
		}

		return response.json()
	}

	/**
	 * Convenience helper for audio messages. Sends as "ptt" when ptt=true,
	 * otherwise as a regular "audio" attachment. Optional seconds/waveform are
	 * forwarded to the backend for WhatsApp voice-note metadata.
	 */
	async sendAudio(
		target: string,
		file: File,
		ptt = false,
		seconds?: number,
		waveform?: string
	): Promise<{ status: string; id: string }> {
		return this.sendMedia(target, file, ptt ? "ptt" : "audio", "", {
			ptt,
			seconds,
			waveform,
		})
	}

	// --- Calls ---------------------------------------------------------------

	async getActiveCall(): Promise<CallState | null> {
		return this.request<CallState | null>("/calls/active")
	}

	async createCall(payload: { target: string; type: CallType }): Promise<CallState> {
		return this.request<CallState>("/calls", {
			method: "POST",
			body: JSON.stringify(payload),
		})
	}

	async createGroupCall(payload: { group_jid: string; participants: string[]; type: CallType }): Promise<CallState> {
		return this.request<CallState>("/calls/group", {
			method: "POST",
			body: JSON.stringify(payload),
		})
	}

	async addCallParticipants(id: string, targets: string[]): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/participants`, {
			method: "POST",
			body: JSON.stringify({ targets }),
		})
	}

	async ringCallParticipant(id: string, target: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/ring?target=${encodeURIComponent(target)}`, {
			method: "POST",
		})
	}

	async answerCall(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/answer`, {
			method: "POST",
		})
	}

	async rejectCall(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/reject`, {
			method: "POST",
		})
	}

	async hangupCall(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/hangup`, {
			method: "POST",
		})
	}

	async getCallHistory(filter?: CallHistoryFilter): Promise<CallHistoryResponse> {
		const q = new URLSearchParams()
		if (filter?.limit) q.set("limit", String(filter.limit))
		if (filter?.before) q.set("before", String(filter.before))
		if (filter?.direction) q.set("direction", filter.direction)
		if (filter?.type) q.set("type", filter.type)
		if (filter?.status) q.set("status", filter.status)
		if (filter?.target) q.set("target", filter.target)
		const qs = q.toString()
		return this.request<CallHistoryResponse>(`/calls/history${qs ? `?${qs}` : ""}`)
	}

	async startVideo(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/video/start`, {
			method: "POST",
		})
	}

	async acceptVideo(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/video/accept`, {
			method: "POST",
		})
	}

	async rejectVideo(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/video/reject`, {
			method: "POST",
		})
	}

	async stopVideo(id: string): Promise<{ status: string }> {
		return this.request<{ status: string }>(`/calls/${encodeURIComponent(id)}/video/stop`, {
			method: "POST",
		})
	}

	// --- Settings -------------------------------------------------------------

	async getSettings(): Promise<SettingsResponse> {
		const resp = await this.request<{
			settings: SettingsMap
			hasGeminiKey?: boolean
			hasFishKey?: boolean
			hasAiKey?: boolean
		}>("/settings")
		return {
			...resp.settings,
			hasGeminiKey: resp.hasGeminiKey,
			hasFishKey: resp.hasFishKey,
			hasAiKey: resp.hasAiKey,
		} as SettingsResponse
	}

	async updateSettings(data: SettingsMap): Promise<SettingsResponse> {
		const resp = await this.request<{
			settings: SettingsMap
			hasGeminiKey?: boolean
			hasFishKey?: boolean
			hasAiKey?: boolean
		}>("/settings", {
			method: "PUT",
			body: JSON.stringify(data),
		})
		return {
			...resp.settings,
			hasGeminiKey: resp.hasGeminiKey,
			hasFishKey: resp.hasFishKey,
			hasAiKey: resp.hasAiKey,
		} as SettingsResponse
	}
}

export const api = new ApiClient()
