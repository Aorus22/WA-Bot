import { create } from "zustand"
import { normalizeChat, type BotApproval, type BotShortcut, type Chat, type ChatState, type Message } from "@/lib/api"

export interface ChatMessagesEntry {
	messages: Message[]
	hasMore: boolean
	hasMoreNext: boolean
	loaded: boolean
	loading: boolean
	loadingMore: boolean
	loadingNewer: boolean
}

interface ChatStore {
	chats: Chat[]
	bots: BotShortcut[]
	approvals: BotApproval[]
	activeChatId: string | null
	chatsLoaded: boolean
	chatsLoading: boolean
	messagesByChat: Record<string, ChatMessagesEntry>
	/** A message the open chat should scroll to (starred list, pinned banner); consumed by ChatArea. */
	jumpTarget: { chatId: string; messageId: string } | null

	setChats: (chats: Chat[]) => void
	setBots: (bots: BotShortcut[]) => void
	setApprovals: (approvals: BotApproval[]) => void
	upsertApproval: (approval: BotApproval, removed: boolean) => void
	setActiveChatId: (chatId: string | null) => void
	setChatsLoaded: (v: boolean) => void
	setChatsLoading: (v: boolean) => void
	upsertChat: (chat: Chat) => void
	patchChatState: (state: ChatState) => void
	/** In-place patch of a chat row (unread badge, preview); absent fields are untouched. */
	patchChat: (chatId: string, patch: Partial<Pick<Chat, "unread" | "lastMsg" | "lastMessageId" | "lastMessageStatus" | "lastMessageFromMe" | "disappearingSecs" | "name" | "readOnly" | "bot">>) => void
	setJumpTarget: (target: { chatId: string; messageId: string } | null) => void
	/** Chat deleted on another device: drop it and its cached messages. */
	removeChat: (chatId: string) => void
	/** Chat cleared on another device: keep it listed but empty. */
	clearChat: (chatId: string) => void
	invalidateMessages: () => void

	ensureChatState: (chatId: string) => void
	setMessages: (chatId: string, msgs: Message[], hasMore: boolean) => void
	prependMessages: (chatId: string, msgs: Message[], hasMore: boolean) => void
	appendMessages: (chatId: string, msgs: Message[]) => void
	upsertMessage: (chatId: string, msg: Message) => void
	patchMessage: (chatId: string, msgId: string, patch: Partial<Message>) => void
	deleteMessage: (chatId: string, msgId: string) => void
	setMessageLoaded: (chatId: string, loaded: boolean) => void
	setMessageLoading: (chatId: string, field: "loading" | "loadingMore" | "loadingNewer", v: boolean) => void
}

/**
 * Frontend ordering guard: chat pages are loaded dynamically (pagination,
 * history-sync imports, WS appends) and the backend's timestamp ordering can
 * carry ties/out-of-order rows. Re-sort ascending (stable) before storing so
 * renderers and date grouping always see a chronological list.
 */
const sortAsc = (msgs: Message[]): Message[] =>
	[...msgs].sort((a, b) => a.timestamp - b.timestamp)

const emptyEntry = (): ChatMessagesEntry => ({
	messages: [],
	hasMore: true,
	hasMoreNext: false,
	loaded: false,
	loading: false,
	loadingMore: false,
	loadingNewer: false,
})

export const useChatStore = create<ChatStore>((set) => ({
	chats: [],
	bots: [],
	approvals: [],
	activeChatId: null,
	chatsLoaded: false,
	chatsLoading: false,
	messagesByChat: {},
	jumpTarget: null,

	setJumpTarget: (target) => set({ jumpTarget: target }),

	setChats: (chats) => set({ chats: chats.map(normalizeChat) }),

	setBots: (bots) => set({ bots }),

	setApprovals: (approvals) => set({ approvals }),

	upsertApproval: (approval, removed) =>
		set((state) => {
			if (!approval?.approvalId) return state
			if (removed) {
				return {
					approvals: state.approvals.filter((a) => a.approvalId !== approval.approvalId),
				}
			}
			const idx = state.approvals.findIndex((a) => a.approvalId === approval.approvalId)
			if (idx === -1) {
				return { approvals: [...state.approvals, approval] }
			}
			const next = [...state.approvals]
			next[idx] = approval
			return { approvals: next }
		}),

	setActiveChatId: (activeChatId) => set({ activeChatId }),

	setChatsLoaded: (v) => set({ chatsLoaded: v }),

	setChatsLoading: (v) => set({ chatsLoading: v }),

	upsertChat: (chat) =>
		set((state) => {
			chat = normalizeChat(chat)
			const existing = state.chats.find((c) => c.id === chat.id)
			if (!existing) {
				return { chats: [chat, ...state.chats] }
			}

			// Preserve unread unless the update explicitly carries one
			const merged: Chat = {
				...existing,
				...chat,
				unread: chat.unread !== undefined ? chat.unread : existing.unread,
			}

			// Move to top if last message/time changed
			const lastChanged =
				chat.lastMsg !== undefined && chat.lastMsg !== existing.lastMsg
				|| chat.lastTime !== undefined && chat.lastTime !== existing.lastTime

			if (lastChanged) {
				return { chats: [merged, ...state.chats.filter((c) => c.id !== chat.id)] }
			}

			return {
				chats: state.chats.map((c) => (c.id === chat.id ? merged : c)),
			}
		}),

	patchChatState: (chatState) =>
		set((state) => ({
			chats: state.chats.map((chat) =>
				chat.id === chatState.chatId
					? { ...chat, ...chatState }
					: chat
			),
		})),

	patchChat: (chatId, patch) =>
		set((state) => ({
			chats: state.chats.map((chat) =>
				chat.id === chatId ? { ...chat, ...patch } : chat
			),
		})),

	removeChat: (chatId) =>
		set((state) => {
			const messagesByChat = { ...state.messagesByChat }
			delete messagesByChat[chatId]
			return {
				chats: state.chats.filter((chat) => chat.id !== chatId),
				messagesByChat,
			}
		}),

	clearChat: (chatId) =>
		set((state) => {
			const prev = state.messagesByChat[chatId]
			return {
				chats: state.chats.map((chat) =>
					chat.id === chatId
						? { ...chat, lastMsg: "", lastMessageId: "", lastMessageStatus: "", lastMessageFromMe: false, unread: 0 }
						: chat
				),
				messagesByChat: prev
					? {
							...state.messagesByChat,
							[chatId]: { ...prev, messages: [], hasMore: false, hasMoreNext: false },
						}
					: state.messagesByChat,
			}
		}),

	invalidateMessages: () =>
		set((state) => ({
			messagesByChat: Object.fromEntries(
				Object.entries(state.messagesByChat).map(([chatId, entry]) => [
					chatId,
					{ ...entry, loaded: false, loading: false },
				])
			),
		})),

	ensureChatState: (chatId) =>
		set((state) => {
			if (state.messagesByChat[chatId]) return state
			return { messagesByChat: { ...state.messagesByChat, [chatId]: emptyEntry() } }
		}),

	setMessages: (chatId, msgs, hasMore) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: {
						...prev,
						messages: sortAsc(msgs),
						hasMore,
						hasMoreNext: false,
						loaded: true,
						loading: false,
					},
				},
			}
		}),

	prependMessages: (chatId, msgs, hasMore) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: {
						...prev,
						messages: [...msgs, ...prev.messages],
						hasMore,
						loadingMore: false,
					},
				},
			}
		}),

	appendMessages: (chatId, msgs) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: {
						...prev,
						messages: sortAsc([...prev.messages, ...msgs]),
						hasMoreNext: msgs.length > 0,
						loadingNewer: false,
					},
				},
			}
		}),

	upsertMessage: (chatId, msg) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			const existingIndex = prev.messages.findIndex((m) => m.id === msg.id)

			// If the incoming message has a real id and matches a pending temp message,
			// replace the temp one in place.
			if (existingIndex === -1 && !msg.id.startsWith("temp-")) {
				const pendingIndex = prev.messages.findIndex(
					(m) =>
						m.status === "pending" &&
						m.id.startsWith("temp-") &&
						(m.content === msg.content ||
							(m.type === msg.type &&
								["image", "video", "sticker", "document", "audio", "ptt", "voice"].includes(m.type)))
				)
				if (pendingIndex !== -1) {
					const next = [...prev.messages]
					next[pendingIndex] = msg
					return {
						messagesByChat: {
							...state.messagesByChat,
							[chatId]: { ...prev, messages: next },
						},
					}
				}
			}

			if (existingIndex !== -1) {
				const next = [...prev.messages]
				next[existingIndex] = msg
				return {
					messagesByChat: {
						...state.messagesByChat,
						[chatId]: { ...prev, messages: next },
					},
				}
			}

			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: { ...prev, messages: sortAsc([...prev.messages, msg]) },
				},
			}
		}),

	patchMessage: (chatId, msgId, patch) =>
		set((state) => {
			const prev = state.messagesByChat[chatId]
			if (!prev) return state
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: {
						...prev,
						messages: prev.messages.map((m) =>
							m.id === msgId ? { ...m, ...patch } : m
						),
					},
				},
			}
		}),

	deleteMessage: (chatId, msgId) =>
		set((state) => {
			const prev = state.messagesByChat[chatId]
			if (!prev) return state
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: {
						...prev,
						messages: prev.messages.filter((m) => m.id !== msgId),
					},
				},
			}
		}),

	setMessageLoaded: (chatId, loaded) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: { ...prev, loaded },
				},
			}
		}),

	setMessageLoading: (chatId, field, v) =>
		set((state) => {
			const prev = state.messagesByChat[chatId] ?? emptyEntry()
			return {
				messagesByChat: {
					...state.messagesByChat,
					[chatId]: { ...prev, [field]: v },
				},
			}
		}),
}))
