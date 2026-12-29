import { useState, useEffect, useRef, memo, useMemo } from "react"
import { Input } from "@/components/ui/input"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { Archive, ChevronDown, ChevronLeft, Megaphone, Network, Pin, Search, Sparkles, Star, VolumeX } from "lucide-react"
import { api, type Chat } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useChatStore } from "@/stores/chatStore"
import { useTypingStore, botStatusOf, typistsOf, typingLabel } from "@/stores/typingStore"
import { toast } from "sonner"
import { NewGroupDialog, JoinGroupDialog } from "./GroupPanels"
import { CommunitySheet, NewCommunityDialog } from "./CommunityPanels"
import { chatTitle, groupByCommunity, loadCollapsed, saveCollapsed, type ChatListEntry } from "./communityList"
import { StarredSheet } from "./StarredSheet"
import { Users, Link as LinkIcon } from "lucide-react"
import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuSub,
    ContextMenuSubContent,
    ContextMenuSubTrigger,
    ContextMenuTrigger,
} from "@/components/ui/context-menu"

interface ChatSidebarProps {
    selectedChatId: string | null
    onChatSelect: (chat: Chat) => void
    onChatsLoaded?: (chats: Chat[]) => void
    chatUpdate?: { 
        chatId: string; 
        lastMsg: string; 
        lastTime: number; 
        msgId: string; 
        status?: string; 
        fromMe?: boolean;
        senderName?: string; 
        chatName?: string; 
        chatAvatar?: string;
        bot?: string;
    } | null
    statusUpdate?: { id: string; status: string } | null
    className?: string
}

// Get avatar URL - prefer actual avatar, fallback to proxy (except Muse, which uses a neutral glyph).
const getAvatarUrl = (chat: Chat): string | undefined => {
	const avatar = (chat.avatar || "").trim()
	if (avatar.length > 0 && !avatar.startsWith("data:")) {
		return api.mediaURL(avatar)
    }
    if (chat.bot === "muse") {
        return undefined
    }
    // Use avatar proxy endpoint
    if (chat.id.includes("@") || chat.id.match(/^\d+$/)) {
        return api.mediaURL(`/avatar/${encodeURIComponent(chat.id)}`)
    }
    return undefined
}

function ChatMessageStatus({ status }: { status: string }) {
    const label = status === "read" ? "Read" : status === "delivered" ? "Delivered" : status === "sent" ? "Sent" : ""
    if (!label) return null

    return (
        <span
            aria-label={label}
            title={label}
            className={cn("inline-flex h-4 w-5 shrink-0 items-center", status === "read" ? "text-[#53bdeb]" : "text-current/60")}
        >
            <svg width="20" height="16" viewBox="0 0 20 16" fill="none" aria-hidden="true">
                {status === "sent" ? (
                    <path d="M13.5 4.5L6.5 11.5L3 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                ) : (
                    <>
                        <path d="M11.5 4.5L5.5 10.5L2.5 7.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                        <path d="M17.5 4.5L11.5 10.5L8.5 7.5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
                    </>
                )}
            </svg>
        </span>
    )
}

export const ChatSidebar = memo(({
    selectedChatId,
    onChatSelect,
    onChatsLoaded,
    chatUpdate,
    statusUpdate,
    className,
}: ChatSidebarProps) => {
    const chats = useChatStore(s => s.chats)
    const bots = useChatStore(s => s.bots)
    const approvals = useChatStore(s => s.approvals)
    const setBots = useChatStore(s => s.setBots)
    const chatsLoaded = useChatStore(s => s.chatsLoaded)
    const chatsLoading = useChatStore(s => s.chatsLoading)
    const setChats = useChatStore(s => s.setChats)
    const setChatsLoaded = useChatStore(s => s.setChatsLoaded)
    const setChatsLoading = useChatStore(s => s.setChatsLoading)
    const upsertChat = useChatStore(s => s.upsertChat)
    const [searchQuery, setSearchQuery] = useState("")
    const [newGroupOpen, setNewGroupOpen] = useState(false)
    const [joinGroupOpen, setJoinGroupOpen] = useState(false)
    const [newCommunityOpen, setNewCommunityOpen] = useState(false)
    const [communityId, setCommunityId] = useState<string | null>(null)
    const [collapsed, setCollapsed] = useState(loadCollapsed)
    const [starredOpen, setStarredOpen] = useState(false)
    const [loading, setLoading] = useState(false)
    const [archivedMode, setArchivedMode] = useState(false)
    const typing = useTypingStore(s => s.typing)
    const botStatus = useTypingStore(s => s.botStatus)
    useTypingStore(s => s.tick)
    const processedUpdateIds = useRef<Set<string>>(new Set())

    useEffect(() => {
        loadChats()
    }, [])

    // Update chat in-place when new message arrives (no flicker)
    useEffect(() => {
        if (chatUpdate && chatUpdate.msgId) {
            // Skip if already processed this update
            if (processedUpdateIds.current.has(chatUpdate.msgId)) {
                return
            }
            processedUpdateIds.current.add(chatUpdate.msgId)

            // If this is a message for the currently selected chat, mark it as read in the backend
            if (chatUpdate.chatId === selectedChatId && chatUpdate.lastMsg !== "") {
                api.markAsRead(selectedChatId).catch(console.error)
            }

            const existingChat = chats.find(c => c.id === chatUpdate.chatId)
            const hasMessage = chatUpdate.status !== undefined || chatUpdate.lastMsg !== ""
            const messageStatus = statusUpdate?.id === chatUpdate.msgId ? statusUpdate.status : chatUpdate.status
            // My own messages (sent from the phone, say) are never unread.
            const isIncoming = chatUpdate.status === "received" || (!chatUpdate.status && chatUpdate.lastMsg !== "")

            if (!existingChat) {
                const newChat: Chat = {
                    id: chatUpdate.chatId,
                    name: chatUpdate.chatName || chatUpdate.senderName || chatUpdate.chatId,
                    avatar: "",
                    lastMsg: chatUpdate.lastMsg,
                    lastTime: chatUpdate.lastTime,
                    lastMessageId: hasMessage ? chatUpdate.msgId : "",
                    lastMessageStatus: hasMessage ? messageStatus || "" : "",
                    lastMessageFromMe: hasMessage && Boolean(chatUpdate.fromMe),
                    unread: selectedChatId === chatUpdate.chatId || !isIncoming ? 0 : 1,
                    isActive: true,
                    isGroup: chatUpdate.chatId.includes("@g.us"),
                    archived: false,
                    pinnedAt: null,
                    muteMode: "off",
                    mutedUntil: null,
                    bot: chatUpdate.bot || undefined,
                }
                upsertChat(newChat)
            } else {
                const currentUnread = Number(existingChat.unread) || 0
                const newUnread = existingChat.id === selectedChatId ? 0 : (isIncoming ? currentUnread + 1 : currentUnread)

                upsertChat({
                    ...existingChat,
                    name: chatUpdate.chatName || existingChat.name,
                    avatar: chatUpdate.chatAvatar !== undefined && (chatUpdate.chatAvatar !== "" || (chatUpdate.bot || existingChat.bot) === "muse")
                        ? chatUpdate.chatAvatar
                        : existingChat.avatar,
                    lastMsg: chatUpdate.lastMsg,
                    lastTime: chatUpdate.lastTime,
                    ...(hasMessage ? {
                        lastMessageId: chatUpdate.msgId,
                        lastMessageStatus: messageStatus || "",
                        lastMessageFromMe: Boolean(chatUpdate.fromMe),
                    } : {}),
                    unread: newUnread,
                    bot: chatUpdate.bot || existingChat.bot,
                })
            }
        }
    }, [chatUpdate, statusUpdate, selectedChatId, chats, upsertChat])

    // Clear unread when chat is selected. With read receipts off the backend
    // keeps the chat unread, and so does the list.
    useEffect(() => {
        if (!selectedChatId) return
        api.markAsRead(selectedChatId)
            .then((res) => {
                if (res.cleared === false) return
                setChats(chats.map(chat => (chat.id === selectedChatId ? { ...chat, unread: 0 } : chat)))
            })
            .catch(console.error)
    }, [selectedChatId])

    const loadChats = async () => {
        if (chatsLoaded || chatsLoading) return
        try {
            setChatsLoading(true)
            setLoading(true)
            api.getBots().then(setBots).catch(() => {})
            const data = await api.getChats()
            // Deduplicate to avoid rendering issues
            const chatMap = new Map<string, Chat>();
            (data || []).forEach(chat => chatMap.set(chat.id, chat));
            const deduped = Array.from(chatMap.values())
            setChats(deduped)
            setChatsLoaded(true)
            onChatsLoaded?.(deduped)
        } catch (error) {
            console.error("Failed to load chats:", error)
            setChats([])
        } finally {
            setChatsLoading(false)
            setLoading(false)
        }
    }

    const archivedChats = useMemo(() => (chats || []).filter(chat => chat.archived), [chats])
    const archivedUnread = useMemo(
        () => archivedChats.reduce((total, chat) => total + (Number(chat.unread) || 0), 0),
        [archivedChats]
    )
    const filteredChats = useMemo(() => {
        const query = searchQuery.toLowerCase()
		return (chats || [])
            .filter((chat) => Boolean(chat.archived) === archivedMode)
            .filter((chat) =>
                query === "" ||
				(chat.name || "").toLowerCase().includes(query) ||
				(chat.communityName || "").toLowerCase().includes(query) ||
				(chat.lastMsg || "").toLowerCase().includes(query) ||
				(chat.bot === "muse" && "muse".includes(query))
            )
            .sort((a, b) => {
                if (a.pinnedAt && !b.pinnedAt) return -1
                if (!a.pinnedAt && b.pinnedAt) return 1
                if (a.pinnedAt && b.pinnedAt && a.pinnedAt !== b.pinnedAt) return b.pinnedAt - a.pinnedAt
                return b.lastTime - a.lastTime
            })
    }, [chats, searchQuery, archivedMode])
    // Search results and the archive stay a flat list.
    const entries = useMemo<ChatListEntry[]>(
        () => archivedMode || searchQuery
            ? filteredChats.map((chat) => ({ type: "chat", chat }))
            : groupByCommunity(filteredChats),
        [filteredChats, archivedMode, searchQuery]
    )
    const toggleCommunity = (jid: string) => {
        const next = new Set(collapsed)
        if (!next.delete(jid)) next.add(jid)
        saveCollapsed(next)
        setCollapsed(next)
    }
    const pinnedCount = useMemo(
        () => filteredChats.filter(chat => Boolean(chat.pinnedAt)).length,
        [filteredChats]
    )

    const applyChatAction = async (chat: Chat, action: "pin" | "archive" | "mute", value: boolean | "off" | "8h" | "1w" | "forever") => {
        try {
            const state = action === "pin"
                ? await api.pinChat(chat.id, Boolean(value))
                : action === "archive"
                    ? await api.archiveChat(chat.id, Boolean(value))
                    : await api.muteChat(chat.id, value as "off" | "8h" | "1w" | "forever")
            useChatStore.getState().patchChatState(state)
        } catch (error) {
            toast.error(error instanceof Error ? error.message : "Failed to update chat")
        }
    }

    const formatTime = (timestamp: number) => {
        const date = new Date(timestamp)
        const now = new Date()
        const isToday = date.toDateString() === now.toDateString()

        if (isToday) {
            return date.toLocaleTimeString("en-US", {
                hour: "2-digit",
                minute: "2-digit",
            })
        }

        return date.toLocaleDateString("en-US", {
            month: "short",
            day: "numeric",
        })
    }

    const renderChat = (chat: Chat, inCommunity = false) => (
        <ContextMenu key={chat.id}>
            <ContextMenuTrigger asChild>
            <div data-chat-item>
            <button
                onClick={() => onChatSelect(chat)}
                data-selected={selectedChatId === chat.id}
                className={cn(
                    "w-full flex items-center gap-4 p-3.5 rounded-card transition-all duration-200 group text-left relative",
                    selectedChatId === chat.id
                        ? "bg-primary/10 shadow-sm"
                        : "hover:bg-muted/50 active:scale-[0.98]"
                )}
            >
                {/* Active Indicator Line */}
                {selectedChatId === chat.id && (
                    <div data-adw-active-indicator className="absolute left-0 top-1/2 -translate-y-1/2 w-1 h-8 bg-primary rounded-r-full" />
                )}

                <div className="relative flex-shrink-0">
                    <Avatar className="h-14 w-14 border-2 border-background shadow-sm group-hover:scale-105 transition-transform duration-200">
                        <AvatarImage src={getAvatarUrl(chat)} />
                        <AvatarFallback className="bg-primary/10 text-primary font-bold text-lg">
                            {chat.bot === "muse" ? (
                                <Sparkles className="h-6 w-6 text-primary" />
                            ) : (
                                (chat.name || "?").charAt(0).toUpperCase()
                            )}
                        </AvatarFallback>
                    </Avatar>
                </div>

                <div className="flex-1 min-w-0 grid grid-cols-[1fr_auto] gap-3 items-center">
                    {/* Left: Name and Message */}
                    <div className="min-w-0 flex flex-col justify-center h-full">
                        {chat.communityName && !inCommunity && (
                            <p className="truncate text-[11px] font-medium text-muted-foreground">{chat.communityName}</p>
                        )}
                        <h3 className={cn(
                            "font-bold truncate group-hover:text-primary transition-colors flex items-center gap-1.5",
                            (Number(chat.unread) || 0) > 0 ? "text-foreground" : "text-foreground/90"
                        )}>
                            {chat.isAnnouncement && <Megaphone className="h-3.5 w-3.5 text-primary shrink-0" />}
                            <span className="truncate">{chatTitle(chat)}</span>
                            {chat.pinnedAt && <Pin className="h-3.5 w-3.5 text-muted-foreground shrink-0" />}
                        </h3>
                        <p className={cn(
                            "text-sm truncate",
                            (Number(chat.unread) || 0) > 0 ? "text-foreground font-semibold" : "text-muted-foreground/80"
                        )}>
                            <span className="inline-flex items-center gap-1 min-w-0">
                                {chat.muteMode !== "off" && <VolumeX className="h-3.5 w-3.5 shrink-0" />}
                                {(() => {
                                    const hasApproval = approvals.some(a => a.chatId === chat.id && a.state === "pending")
                                    const label = hasApproval
                                        ? "Approval needed"
                                        : (botStatusOf(botStatus, chat.id)
                                            ?? typingLabel(typistsOf(typing, chat.id, jid => chats.find(c => c.id === jid)?.name), chat.isGroup))
                                    return label
                                        ? <span className={cn("truncate font-medium", hasApproval ? "text-[var(--chat-danger-text,var(--destructive))]" : "text-emerald-500")}>{label}</span>
                                        : <>
                                            {chat.lastMessageFromMe && <ChatMessageStatus status={chat.lastMessageStatus} />}
                                            <span className="truncate">{chat.lastMsg || "Tap to chat"}</span>
                                        </>
                                })()}
                            </span>
                        </p>
                    </div>

                    {/* Right: Time and Badge */}
                    <div className="flex flex-col items-end justify-between shrink-0 self-stretch py-0.5 min-w-[48px]">
                        <span className={cn(
                            "text-[11px] font-medium uppercase tracking-tighter transition-colors duration-300",
                            (Number(chat.unread) || 0) > 0 ? "text-[#00a884] font-bold" : "text-muted-foreground/70"
                        )}>
                            {chat.lastTime > 0 && formatTime(chat.lastTime)}
                        </span>

                        {(Number(chat.unread) || 0) > 0 && (
                            <div className="bg-[#00a884] text-white min-w-[20px] h-5 px-1.5 rounded-full text-[10px] font-bold flex items-center justify-center shadow-sm ring-1 ring-background">
                                {chat.unread}
                            </div>
                        )}
                    </div>
                </div>
            </button>
            </div>
            </ContextMenuTrigger>
            <ContextMenuContent className="w-48">
                <ContextMenuItem onSelect={() => applyChatAction(chat, "pin", !chat.pinnedAt)}>
                    <Pin className="h-4 w-4" /> {chat.pinnedAt ? "Unpin" : "Pin"}
                </ContextMenuItem>
                <ContextMenuItem onSelect={() => applyChatAction(chat, "archive", !chat.archived)}>
                    <Archive className="h-4 w-4" /> {chat.archived ? "Unarchive" : "Archive"}
                </ContextMenuItem>
                <ContextMenuSeparator />
                {chat.muteMode !== "off" ? (
                    <ContextMenuItem onSelect={() => applyChatAction(chat, "mute", "off")}>
                        <VolumeX className="h-4 w-4" /> Unmute
                    </ContextMenuItem>
                ) : (
                    <ContextMenuSub>
                        <ContextMenuSubTrigger><VolumeX className="h-4 w-4" /> Mute</ContextMenuSubTrigger>
                        <ContextMenuSubContent className="w-40">
                            <ContextMenuItem onSelect={() => applyChatAction(chat, "mute", "8h")}>8 hours</ContextMenuItem>
                            <ContextMenuItem onSelect={() => applyChatAction(chat, "mute", "1w")}>1 week</ContextMenuItem>
                            <ContextMenuItem onSelect={() => applyChatAction(chat, "mute", "forever")}>Always</ContextMenuItem>
                        </ContextMenuSubContent>
                    </ContextMenuSub>
                )}
            </ContextMenuContent>
        </ContextMenu>
    )

    return (
        <div data-chat-sidebar className={cn("flex flex-col h-full max-h-full bg-background border-r border-border/40 overflow-hidden", className)}>
            {/* Header */}
            <div className="flex flex-col p-5 space-y-4 shrink-0">
                <div data-chat-list-header className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                        {archivedMode && (
                            <button
                                aria-label="Back to messages"
                                onClick={() => setArchivedMode(false)}
                                className="rounded-button p-1.5 hover:bg-muted"
                            >
                                <ChevronLeft className="h-5 w-5" />
                            </button>
                        )}
                        <h2 className="text-2xl font-bold tracking-tight">{archivedMode ? "Archived" : "Messages"}</h2>
                    </div>
                    {!archivedMode && (
                        <div className="flex items-center gap-1">
                            <button
                                aria-label="Starred messages"
                                title="Starred messages"
                                onClick={() => setStarredOpen(true)}
                                className="rounded-button p-2 hover:bg-muted text-muted-foreground hover:text-primary transition-colors"
                            >
                                <Star className="h-4.5 w-4.5" />
                            </button>
                            <button
                                aria-label="New group"
                                onClick={() => setNewGroupOpen(true)}
                                className="rounded-button p-2 hover:bg-muted text-muted-foreground hover:text-primary transition-colors"
                            >
                                <Users className="h-4.5 w-4.5" />
                            </button>
                            <button
                                aria-label="New community"
                                title="New community"
                                onClick={() => setNewCommunityOpen(true)}
                                className="rounded-button p-2 hover:bg-muted text-muted-foreground hover:text-primary transition-colors"
                            >
                                <Network className="h-4.5 w-4.5" />
                            </button>
                            <button
                                aria-label="Join via link"
                                onClick={() => setJoinGroupOpen(true)}
                                className="rounded-button p-2 hover:bg-muted text-muted-foreground hover:text-primary transition-colors"
                            >
                                <LinkIcon className="h-4.5 w-4.5" />
                            </button>
                        </div>
                    )}
                </div>

                {/* Search - Expandable or always visible */}
                <div className="relative group">
                    <Search className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground transition-colors group-focus-within:text-primary" />
                    <Input
                        placeholder="Search conversations..."
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        className="pl-10 h-10 bg-muted/50 border-none focus-visible:ring-1 focus-visible:ring-primary/20 rounded-xl"
                    />
                </div>
            </div>

            {/* Chat List */}
            {(() => {
                const visibleBots = (bots || []).filter((b) => b.hasChat && b.jid)
                const listBottomPad = visibleBots.length >= 2 ? "pb-28" : visibleBots.length === 1 ? "pb-20" : "pb-4"
                return (
            <div className="relative flex-1 min-h-0 flex flex-col">
            <div data-sidebar-scroll className="flex-1 overflow-y-auto px-2 min-h-0">
            {!archivedMode && !searchQuery && !loading && (
                <button
                    onClick={() => setArchivedMode(true)}
                    className="w-full flex items-center gap-4 px-4 py-3 rounded-card hover:bg-muted/50 text-left mb-1"
                >
                    <span className="h-11 w-11 rounded-full bg-muted flex items-center justify-center">
                        <Archive className="h-5 w-5 text-[#00a884]" />
                    </span>
                    <span className="flex-1 font-semibold">Archived</span>
                    {archivedUnread > 0 && <span className="text-xs font-bold text-[#00a884]">{archivedUnread}</span>}
                </button>
            )}
				{!archivedMode && !searchQuery && !loading && pinnedCount > 0 && (
					<div className="flex items-center gap-2 px-4 pt-2 pb-1 text-xs font-semibold text-muted-foreground">
						<Pin className="h-3.5 w-3.5" />
						<span>Pinned</span>
						<span className="opacity-70">{pinnedCount}</span>
					</div>
				)}
				{loading ? (
                <div className="flex flex-col items-center justify-center py-12 space-y-3 opacity-50">
                    <div className="w-8 h-8 border-2 border-primary/30 border-t-primary rounded-full animate-spin" />
                    <p className="text-sm font-medium">Syncing chats...</p>
                </div>
            ) : filteredChats.length === 0 ? (
                <div className="flex flex-col items-center justify-center py-12 px-6 text-center space-y-2 opacity-60">
                    <div className="w-12 h-12 bg-muted rounded-full flex items-center justify-center mb-2">
                        <Search className="h-6 w-6" />
                    </div>
                    <p className="text-sm font-semibold">{searchQuery ? "No results found" : "No messages yet"}</p>
                    <p className="text-xs text-muted-foreground">
                        {searchQuery ? `We couldn't find anything for "${searchQuery}"` : "New messages will appear here as they arrive."}
                    </p>
                </div>
            ) : (
                <div className={cn("space-y-1", listBottomPad)}>
                    {entries.map((entry) => entry.type === "chat" ? renderChat(entry.chat) : (
                        <div key={entry.jid} data-community>
                            <div className="flex items-center gap-1 px-2 pt-2 pb-1">
                                <button
                                    aria-label={collapsed.has(entry.jid) ? "Show groups" : "Hide groups"}
                                    onClick={() => toggleCommunity(entry.jid)}
                                    className="rounded-button p-1.5 hover:bg-muted text-muted-foreground"
                                >
                                    <ChevronDown className={cn("h-4 w-4 transition-transform", collapsed.has(entry.jid) && "-rotate-90")} />
                                </button>
                                <button
                                    title="Community info"
                                    onClick={() => setCommunityId(entry.jid)}
                                    className="flex flex-1 min-w-0 items-center gap-2 rounded-button px-1.5 py-1 text-left hover:bg-muted"
                                >
                                    <Network className="h-4 w-4 shrink-0 text-primary" />
                                    <span className="flex-1 truncate text-sm font-bold">{entry.name}</span>
                                    {collapsed.has(entry.jid) && entry.unread > 0 && (
                                        <span className="text-xs font-bold text-[#00a884]">{entry.unread}</span>
                                    )}
                                </button>
                            </div>
                            {!collapsed.has(entry.jid) && <div className="space-y-1 pl-3">{entry.chats.map((chat) => renderChat(chat, true))}</div>}
                        </div>
                    ))}
                </div>
            )}
            </div>
            {visibleBots.length > 0 && (() => {
                const hasAnyPendingApproval = approvals.some((a) => a.state === "pending")
                return (
                <div className="absolute bottom-3 right-3 flex flex-col items-center gap-2.5 pointer-events-none">
                    {visibleBots.map((bot) => {
                        const label = bot.name?.trim() || (bot.kind === "muse" ? "Muse" : "Meta AI")
                        const avatarSrc = bot.avatar ? api.mediaURL(bot.avatar) : undefined
                        return (
                            <button
                                key={bot.kind}
                                type="button"
                                aria-label={label}
                                title={label}
                                onClick={() => {
                                    const target = chats.find((c) => c.id === bot.jid)
                                    if (target) {
                                        onChatSelect(target)
                                    }
                                }}
                                className="pointer-events-auto relative flex h-11 w-11 items-center justify-center rounded-full border border-border bg-popover shadow-md transition-transform hover:scale-105 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                            >
                                <Avatar className="h-10 w-10 overflow-hidden rounded-full">
                                    {avatarSrc && <AvatarImage src={avatarSrc} alt={label} />}
                                    <AvatarFallback className="bg-primary/15 text-primary">
                                        <Sparkles className="h-5 w-5" />
                                    </AvatarFallback>
                                </Avatar>
                                {bot.kind === "muse" && hasAnyPendingApproval && (
                                    <span
                                        aria-label="Approval needed"
                                        className="absolute right-0.5 top-0.5 h-2.5 w-2.5 rounded-full border border-popover bg-[var(--approval-danger-dot,var(--destructive))]"
                                    />
                                )}
                            </button>
                        )
                    })}
                </div>
                )
            })()}
            </div>
                )
            })()}
                    <NewGroupDialog open={newGroupOpen} onOpenChange={setNewGroupOpen} />
            <JoinGroupDialog open={joinGroupOpen} onOpenChange={setJoinGroupOpen} />
            <NewCommunityDialog open={newCommunityOpen} onOpenChange={setNewCommunityOpen} onCreated={setCommunityId} />
            <CommunitySheet
                communityId={communityId}
                onClose={() => setCommunityId(null)}
                onOpenGroup={(jid) => {
                    const target = chats.find(chat => chat.id === jid)
                    if (!target) {
                        toast.error("That chat is no longer in your list")
                        return
                    }
                    setCommunityId(null)
                    onChatSelect(target)
                }}
            />
            <StarredSheet
                open={starredOpen}
                onClose={() => setStarredOpen(false)}
                onSelect={(message) => {
                    const target = chats.find(chat => chat.id === message.chatId)
                    if (!target) {
                        toast.error("That chat is no longer in your list")
                        return
                    }
                    setStarredOpen(false)
                    useChatStore.getState().setJumpTarget({ chatId: message.chatId, messageId: message.id })
                    onChatSelect(target)
                }}
            />
</div>
    )
})
