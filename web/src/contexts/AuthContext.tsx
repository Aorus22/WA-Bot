import { createContext, useContext, useState, useEffect, useCallback, useRef, type ReactNode } from "react"
import { useWebSocket, type WSMessage } from "@/hooks/use-websocket"
import { emitWSMessage } from "@/lib/ws-bus"
import { api, type BotApproval, type Message } from "@/lib/api"
import { useChatStore } from "@/stores/chatStore"

interface ChatUpdate {
	chatId: string
	lastMsg: string
	lastTime: number
	msgId: string
	status?: string
	fromMe?: boolean
	senderName?: string
	chatName?: string
	chatAvatar?: string
	bot?: string
}

interface AuthState {
	isLoggedIn: boolean | null
	qrCode: string | null
	isConnected: boolean
	incomingMessage: { chatId: string; message: Message } | null
	chatUpdate: ChatUpdate | null
	statusUpdate: { id: string; status: string } | null
	isLogoutDialogOpen: boolean
	setIsLogoutDialogOpen: (open: boolean) => void
	logout: () => Promise<void>
}

const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
	const [isLoggedIn, setIsLoggedIn] = useState<boolean | null>(null)
	const [qrCode, setQrCode] = useState<string | null>(null)
	const [isLogoutDialogOpen, setIsLogoutDialogOpen] = useState(false)
	const [incomingMessage, setIncomingMessage] = useState<{ chatId: string; message: Message } | null>(null)
	const [chatUpdate, setChatUpdate] = useState<ChatUpdate | null>(null)
	const [statusUpdate, setStatusUpdate] = useState<{ id: string; status: string } | null>(null)
	const processedMsgIds = useRef<Set<string>>(new Set())
	const notifiedApprovals = useRef<Set<string>>(new Set())

	const maybeNotifyApproval = useCallback((approval: BotApproval) => {
		if (!approval?.approvalId || approval.state !== "pending") return
		if (notifiedApprovals.current.has(approval.approvalId)) return
		notifiedApprovals.current.add(approval.approvalId)

		if (typeof Notification === "undefined" || Notification.permission !== "granted") return
		const state = useChatStore.getState()
		const focused = typeof document !== "undefined" ? document.hasFocus() : false
		if (focused && state.activeChatId === approval.chatId) return

		const chat = state.chats.find((c) => c.id === approval.chatId)
		const now = Date.now()
		const isMuted =
			chat?.muteMode === "forever" ||
			(chat?.muteMode === "until" && chat.mutedUntil != null && chat.mutedUntil > now)
		if (chat?.archived || isMuted) return

		const title = chat?.name?.trim() || "Muse"
		try {
			new Notification(title, {
				body: "Approval needed",
				tag: `approval:${approval.approvalId}`,
				silent: approval.attentionMode === "background",
			})
		} catch {
			// Browser rejected Notification constructor (e.g., restricted context).
		}
	}, [])

	const handleWSMessage = useCallback((message: WSMessage) => {
		emitWSMessage(message)
		switch (message.type) {
			case "qr_code":
				if (message.payload && message.payload.code) {
					setQrCode(message.payload.code)
					setIsLoggedIn(false)
				}
				break
			case "auth_success":
				setIsLoggedIn(true)
				setQrCode(null)
				break
			case "new_message": {
				const payload = message.payload
				if (processedMsgIds.current.has(payload.id)) break
				processedMsgIds.current.add(payload.id)
				setIncomingMessage({
					chatId: payload.chatId,
					message: {
						id: payload.id,
						chatId: payload.chatId,
						from: payload.from,
						to: payload.to,
						content: payload.content,
						timestamp: payload.timestamp,
						status: payload.status,
						type: payload.type,
						mediaUrl: payload.mediaUrl,
						isAutomatic: payload.isAutomatic,
						senderName: payload.senderName,
						replyToId: payload.replyToId,
						forwarded: payload.forwarded,
						reactions: payload.reactions,
						extra: payload.extra,
					},
				})
				setChatUpdate({
					chatId: payload.chatId,
					lastMsg: payload.content,
					lastTime: payload.timestamp,
					msgId: payload.id,
					status: payload.status,
					fromMe: payload.from === "me",
					senderName: payload.senderName,
					chatName: payload.chatName,
					bot: typeof payload.bot === "string" && payload.bot ? payload.bot : undefined,
				})
				break
			}
			case "message_reaction":
				if (message.payload?.id) {
					useChatStore.getState().patchMessage(message.payload.chatId, message.payload.id, {
						reactions: message.payload.reactions || [],
					})
				}
				break
			case "poll_update":
				if (message.payload?.id) {
					useChatStore.getState().patchMessage(message.payload.chatId, message.payload.id, {
						extra: message.payload.extra,
					})
				}
				break
			case "album_update":
				if (message.payload?.id) {
					useChatStore.getState().patchMessage(message.payload.chatId, message.payload.id, {
						extra: message.payload.extra,
						...(message.payload.content ? { content: message.payload.content } : {}),
					})
				}
				break
			case "message_deleted":
				if (message.payload) {
					setIncomingMessage({
						chatId: message.payload.chatId,
						message: { id: message.payload.id, type: "deleted" } as any,
					})
				}
				break
			case "message_revoked":
				if (message.payload?.id) {
					useChatStore.getState().patchMessage(message.payload.chatId, message.payload.id, {
						revokedAt: message.payload.revokedAt || Date.now(),
					})
				}
				break
			case "message_edited":
				if (message.payload) {
					setIncomingMessage({
						chatId: message.payload.chatId,
						message: { id: message.payload.id, content: message.payload.content, extra: message.payload.extra, type: "edited" } as any,
					})
				}
				break
			case "message_status":
				if (message.payload) {
					const chat = useChatStore.getState().chats.find((item) => item.lastMessageId === message.payload.id)
					if (chat?.lastMessageFromMe) {
						useChatStore.getState().patchChat(chat.id, { lastMessageStatus: message.payload.status })
					}
					setStatusUpdate({
						id: message.payload.id,
						status: message.payload.status,
					})
				}
				break
			case "chat_name_update":
				if (message.payload) {
					setChatUpdate({
						chatId: message.payload.chatId,
						lastMsg: "",
						lastTime: Date.now(),
						msgId: "name-update-" + Date.now(),
						chatName: message.payload.name,
						chatAvatar: message.payload.avatar,
						bot: typeof message.payload.bot === "string" && message.payload.bot ? message.payload.bot : undefined,
					})
				}
				break
			case "group_updated":
				if (message.payload?.group?.name) {
					const { name, announce, ownRole } = message.payload.group
					useChatStore.getState().patchChat(message.payload.chatId, {
						name,
						readOnly: Boolean(announce) && ownRole !== "admin" && ownRole !== "superadmin",
					})
				}
				break
			case "chat_state":
				if (message.payload?.chatId) {
					useChatStore.getState().patchChatState(message.payload)
				}
				break
			case "chat_update":
				if (message.payload?.chatId) {
					const { chatId, unread, lastMsg, disappearingSecs, bot } = message.payload
					useChatStore.getState().patchChat(chatId, {
						...(typeof unread === "number" ? { unread } : {}),
						...(typeof lastMsg === "string" ? { lastMsg } : {}),
						...(typeof disappearingSecs === "number" ? { disappearingSecs } : {}),
						...(typeof bot === "string" && bot ? { bot } : {}),
					})
				}
				break
			case "message_starred":
				if (message.payload?.id) {
					useChatStore.getState().patchMessage(message.payload.chatId, message.payload.id, {
						starred: Boolean(message.payload.starred),
					})
				}
				break
			case "chat_deleted":
				if (message.payload?.chatId) {
					useChatStore.getState().removeChat(message.payload.chatId)
				}
				break
			case "chat_cleared":
				if (message.payload?.chatId) {
					useChatStore.getState().clearChat(message.payload.chatId)
				}
				break
			case "chats_changed":
				useChatStore.getState().invalidateMessages()
				api.getChats()
					.then((chats) => useChatStore.getState().setChats(chats || []))
					.catch((error) => console.error("Failed to refresh chats:", error))
				api.getBots()
					.then((bots) => useChatStore.getState().setBots(bots || []))
					.catch((error) => console.error("Failed to refresh bots:", error))
				break
			case "bots_changed":
				api.getBots()
					.then((bots) => useChatStore.getState().setBots(bots || []))
					.catch((error) => console.error("Failed to refresh bots:", error))
				api.getChats()
					.then((chats) => useChatStore.getState().setChats(chats || []))
					.catch((error) => console.error("Failed to refresh chats:", error))
				break
			case "bot_approval": {
				const approval = message.payload?.approval as BotApproval | undefined
				const removed = Boolean(message.payload?.removed)
				if (approval?.approvalId) {
					if (!removed) {
						maybeNotifyApproval(approval)
					}
					useChatStore.getState().upsertApproval(approval, removed)
				}
				break
			}
		}
	}, [maybeNotifyApproval])

	const { isConnected } = useWebSocket("user-1", handleWSMessage)

	const checkLoginStatus = useCallback(async () => {
		try {
			const status = await api.getStatus()
			setIsLoggedIn(status.isLoggedIn)
		} catch {
			setIsLoggedIn(false)
		}
	}, [])

	const logout = async () => {
		try {
			await api.logout()
			notifiedApprovals.current.clear()
			useChatStore.getState().setApprovals([])
			setIsLoggedIn(false)
			setQrCode(null)
			setIsLogoutDialogOpen(false)
		} catch { /* ignore */ }
	}

	useEffect(() => {
		checkLoginStatus()
	}, [checkLoginStatus])

	useEffect(() => {
		if (!isLoggedIn || !isConnected) return
		api.getApprovals()
			.then((approvals) => {
				for (const approval of approvals) {
					maybeNotifyApproval(approval)
				}
				useChatStore.getState().setApprovals(approvals)
			})
			.catch(() => {})
	}, [isLoggedIn, isConnected, maybeNotifyApproval])

	return (
		<AuthContext.Provider value={{
			isLoggedIn, qrCode, isConnected,
			incomingMessage, chatUpdate, statusUpdate,
			isLogoutDialogOpen, setIsLogoutDialogOpen,
			logout,
		}}>
			{children}
		</AuthContext.Provider>
	)
}

export function useAuth() {
	const ctx = useContext(AuthContext)
	if (!ctx) throw new Error("useAuth must be used within AuthProvider")
	return ctx
}
