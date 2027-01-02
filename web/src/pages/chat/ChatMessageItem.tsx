import { useRef, useState, useEffect, memo } from "react"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { cn } from "@/lib/utils"
import type { Message } from "@/lib/api"
import { FileText, MoreVertical, Reply, Edit3, Trash2, Download, ExternalLink, Bot, Mic, Forward, SmilePlus, Star, Pin, PinOff, Hourglass, Ban, Volume2, Loader2 } from "lucide-react"
import { LazyMedia } from "@/components/LazyMedia"
import { isMarkdownContent } from "./renderMd"
import { WAAudioPlayer } from "./WAAudioPlayer"
import { PollBubble, LocationBubble, ContactBubble, ReactionChips, ForwardedLabel, LinkPreviewCard, ViewOnceStrip, StatusReplyQuote, AlbumBubble, InteractiveBubble } from "./MessageBubbles"
import { AIResponseBubble } from "./AIResponseBubble"

// Ensure only one sound sticker plays at a time across the chat list.
let activeStickerAudioEl: HTMLAudioElement | null = null
let activeStickerStopCb: (() => void) | null = null

const QUICK_REACTIONS = ["👍", "❤️", "😂", "😮", "😢", "🙏", "👎"]

const PIN_DURATIONS = [
	{ label: "24 hours", seconds: 86400 },
	{ label: "7 days", seconds: 604800 },
	{ label: "30 days", seconds: 2592000 },
]

// What the hourglass in a bubble says. The message stays here either way.
const disappearingLabel = (expiresAt: number) =>
	Date.now() < expiresAt
		? `Disappears ${new Date(expiresAt).toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}`
		: "Disappeared on phone · kept here"

/** What a reply quote says when the original has no text of its own. */
function quoteMediaLabel(message: Partial<Message>): string {
	switch (message.type) {
		case "image": return "📷 Photo"
		case "video": return "🎥 Video"
		case "gif": return "GIF"
		case "sticker": return "Sticker"
		case "audio":
		case "ptt":
		case "voice": return "🎤 Voice message"
		case "document": return `📄 ${message.content && !message.content.startsWith("[") ? message.content : "Document"}`
		case "location": return "📍 Location"
		case "contact": return "👤 Contact"
		case "poll": return "📊 Poll"
		case "album": return "🖼️ Album"
		case "interactive": return "🔘 Interactive"
		default: return "Open original message"
	}
}

export const ChatMessageItem = memo(({
	message,
	isMe,
	isLastInSequence,
	isFirstInSequence,
	chat,
	repliedMsg,
	onReply,
	onNavigateToReply,
	onViewedBy,
	onEdit,
	onDelete,
	onImageClick,
	onDownload,
	formatTime,
	renderFormattedContent,
	getMediaUrl,
	getAvatarUrl,
	groupMembers,
	isHighlighted,
	onReact,
	onForward,
	onVote,
	onStar,
	onPin,
	isPinned,
	onQuickReply,
	onOpenAlbum,
}: any) => {
	const [menuOpen, setMenuOpen] = useState(false)
	// Second step of the Pin item: pick how long it stays pinned.
	const [pinStep, setPinStep] = useState(false)
	const swipeRef = useRef(0)
	const rowRef = useRef<HTMLDivElement>(null)
	const iconRef = useRef<HTMLDivElement>(null)
	const startX = useRef(0)
	const startY = useRef(0)
	const threshold = 60
	const mentionJids: string[] = message.extra?.mentions ?? []
	const mentionNames: Record<string, string> = message.extra?.mentionNames ?? {}
	const displayContent = (message.content || "").replace(/@(\d+)/g, (token: string, number: string) => {
		const mentionedJid = mentionJids.find((jid) => jid.split("@")[0] === number)
		if (!mentionedJid) return token
		const participant = groupMembers?.find((member: any) => member.jid === mentionedJid || member.jid.split("@")[0] === number)
		if (participant) return `@${participant.name || participant.jid.split("@")[0]}`
		const savedName = mentionNames[mentionedJid]
		return savedName ? `@${savedName}` : token
	})

	const applySwipe = (x: number) => {
		swipeRef.current = x
		if (rowRef.current) rowRef.current.style.transform = `translateX(${x}px)`
		if (iconRef.current) {
			iconRef.current.style.opacity = String(Math.min(x / threshold, 1))
			iconRef.current.style.transform = `translateX(${x - 40}px)`
		}
	}

	const handleTouchStart = (e: React.TouchEvent) => {
		startX.current = e.touches[0].clientX
		startY.current = e.touches[0].clientY
		if (rowRef.current) rowRef.current.style.transition = "none"
	}

	const handleTouchMove = (e: React.TouchEvent) => {
		const diffX = e.touches[0].clientX - startX.current
		const diffY = e.touches[0].clientY - startY.current
		if (diffX > 0 && Math.abs(diffX) > Math.abs(diffY) * 1.3) {
			applySwipe(Math.min(diffX, threshold + 20))
		}
	}

	const handleTouchEnd = () => {
		if (rowRef.current) rowRef.current.style.transition = "transform 300ms ease-out"
		if (swipeRef.current >= threshold) {
			applySwipe(0)
			onReply()
		} else {
			applySwipe(0)
		}
	}

	const isPending = message.status === "pending"
	const isFailed = message.status === "failed"
	const isRevoked = !!message.revokedAt
	const isImage = message.type === "image"
	const isVideo = message.type === "video"
	const isSticker = message.type === "sticker"
	const stickerAudioUrl = isSticker && message.extra?.stickerAudioUrl ? getMediaUrl(message.extra.stickerAudioUrl) : ""
	const [isPlayingStickerAudio, setIsPlayingStickerAudio] = useState(false)

	useEffect(() => {
		return () => {
			if (isPlayingStickerAudio && activeStickerAudioEl) {
				activeStickerAudioEl.pause()
				activeStickerAudioEl = null
				activeStickerStopCb = null
			}
		}
	}, [isPlayingStickerAudio])

	const toggleStickerAudio = () => {
		if (!stickerAudioUrl) return
		if (isPlayingStickerAudio && activeStickerAudioEl) {
			activeStickerAudioEl.pause()
			activeStickerAudioEl.currentTime = 0
			activeStickerAudioEl = null
			activeStickerStopCb = null
			setIsPlayingStickerAudio(false)
			return
		}
		if (activeStickerAudioEl) {
			activeStickerAudioEl.pause()
			activeStickerAudioEl.currentTime = 0
			activeStickerStopCb?.()
			activeStickerAudioEl = null
			activeStickerStopCb = null
		}
		const audio = new Audio(stickerAudioUrl)
		activeStickerAudioEl = audio
		activeStickerStopCb = () => setIsPlayingStickerAudio(false)
		setIsPlayingStickerAudio(true)
		audio.onended = () => {
			if (activeStickerAudioEl === audio) {
				activeStickerAudioEl = null
				activeStickerStopCb = null
			}
			setIsPlayingStickerAudio(false)
		}
		audio.onerror = () => {
			if (activeStickerAudioEl === audio) {
				activeStickerAudioEl = null
				activeStickerStopCb = null
			}
			setIsPlayingStickerAudio(false)
		}
		audio.play().catch(() => {
			if (activeStickerAudioEl === audio) {
				activeStickerAudioEl = null
				activeStickerStopCb = null
			}
			setIsPlayingStickerAudio(false)
		})
	}
	// Only plain text can be edited; a link preview's thumbnail does not make it media.
	const canEdit = isMe && !isRevoked && (!message.type || message.type === "text")
	const isDocument = message.type === "document"
	const audioUrl = message.extra?.ai?.audioUrl || message.mediaUrl
	const isAudio = !!message.extra?.ai?.audioUrl || message.type === "audio" || message.type === "ptt" || message.type === "voice"
	const isPoll = message.type === "poll"
	const isLocation = message.type === "location"
	const isContact = message.type === "contact"
	const isGif = message.type === "gif"
	const isMedia = message.mediaUrl && message.mediaUrl.length > 0
	const showSenderInfo = !isMe && chat?.isGroup && isFirstInSequence
	const isViewOnce = Boolean(message.extra?.viewOnce) && (isImage || isVideo)

	return (
		<div
			id={message.id}
			className={cn(
				"flex w-full group animate-in fade-in slide-in-from-bottom-2 duration-300 relative transition-colors",
				isMe ? "justify-end" : "justify-start",
				isLastInSequence ? "mb-4" : "mb-1",
				isHighlighted && "bg-primary/10 rounded-xl"
			)}
		>
			<div
				ref={iconRef}
				className="absolute left-0 top-1/2 -translate-y-1/2"
				style={{ opacity: 0, transform: "translateX(-40px)" }}
			>
				<div className="bg-primary/20 p-2 rounded-full">
					<Reply className="h-4 w-4 text-primary" />
				</div>
			</div>

			<div
				ref={rowRef}
			        className={cn(
			                "max-w-[85%] sm:max-w-[70%] flex relative gap-3 will-change-transform min-w-0",
			                isMe ? "flex-row-reverse" : "flex-row"
			        )}
				onTouchStart={handleTouchStart}
				onTouchMove={handleTouchMove}
				onTouchEnd={handleTouchEnd}
			>
				{!isMe && chat?.isGroup && (
					<div className="w-8 flex-shrink-0 mt-0">
						{isFirstInSequence && (
							<Avatar className="h-8 w-8 border-2 border-background shadow-sm">
								<AvatarImage src={getAvatarUrl(message.from)} />
								<AvatarFallback className="text-[10px] bg-primary/10 text-primary font-bold">
									{message.senderName?.charAt(0).toUpperCase() || "?"}
								</AvatarFallback>
							</Avatar>
						)}
					</div>
				)}

					<div className={cn("flex flex-col min-w-0 max-w-full", isMe ? "items-end" : "items-start")}>
						{showSenderInfo && (
							<span className="text-[11px] font-bold mb-1 ml-1 text-primary/80">{message.senderName || message.from.split("@")[0]}</span>
						)}

						<ReactionChips reactions={message.reactions} isMe={isMe} onReact={onReact} />

						{message.extra?.statusReply && (
							<StatusReplyQuote reply={message.extra.statusReply} getMediaUrl={getMediaUrl} />
						)}

						{repliedMsg && !message.extra?.statusReply && (() => {
							const original = repliedMsg as Partial<Message>
							const text = (original.content || "").trim()
							const placeholder = !text || (text.startsWith("[") && text.endsWith("]"))
							const label = !placeholder ? text : quoteMediaLabel(original)
							const thumb = original.mediaUrl && ["image", "sticker", "gif"].includes(original.type || "") ? getMediaUrl(original.mediaUrl) : ""
							return (
								<div
									className="mb-0 p-2 bg-black/5 dark:bg-white/5 border-l-4 border-primary text-[12px] opacity-80 cursor-pointer hover:opacity-100 hover:bg-black/10 dark:hover:bg-white/10 transition relative z-10 max-w-[65vw] sm:max-w-[320px] overflow-hidden flex items-center gap-2"
									onClick={() => onNavigateToReply?.(repliedMsg.id)}
								>
									<div className="min-w-0 flex-1">
										<p className="font-bold text-primary truncate">{repliedMsg.from === "me" ? "You" : (repliedMsg as Partial<Message>).senderName || "Unknown"}</p>
										<p className="truncate opacity-70">{label}</p>
									</div>
									{thumb && <img src={thumb} alt="" className="h-10 w-10 rounded object-cover shrink-0" />}
								</div>
							)
						})()}

					{isSticker ? (
					        <div
							className="relative group/sticker cursor-pointer z-10"
							onClick={(e) => {
								e.stopPropagation()
								if (stickerAudioUrl) {
									toggleStickerAudio()
								} else {
									onImageClick(getMediaUrl(message.mediaUrl), e.currentTarget, message.id, true)
								}
							}}
						>
							<div className="w-[160px] h-[160px] flex items-center justify-center">
								{isMedia ? (
									<LazyMedia 
										src={getMediaUrl(message.mediaUrl)} 
										alt="Sticker" 
										className="max-w-full max-h-full object-contain"
										containerClassName="w-full h-full flex items-center justify-center bg-transparent"
										loading="lazy"
									/>
								) : (
									<div className="w-full h-full bg-muted rounded-xl flex items-center justify-center text-[10px] text-muted-foreground uppercase tracking-widest">
										Sticker
									</div>
								)}
							</div>
							{stickerAudioUrl && (
								<div
									title={isPlayingStickerAudio ? "Stop sound" : "Play sound"}
									className={cn(
										"absolute bottom-1.5 left-1.5 flex items-center justify-center w-6 h-6 rounded-full backdrop-blur-sm text-white transition-colors",
										isPlayingStickerAudio ? "bg-primary text-primary-foreground" : "bg-black/55"
									)}
								>
									<Volume2 className="h-3.5 w-3.5" />
								</div>
							)}
							<div className={cn("absolute bottom-1 right-1 px-1.5 py-0.5 rounded-full bg-black/30 backdrop-blur-sm text-[10px] text-white opacity-0 group-hover/sticker:opacity-100 transition-opacity", isMe ? "right-1" : "left-1")}>
								{formatTime(message.timestamp)}
							</div>
						</div>
					) : (
						<div
							data-message-bubble
							data-message-owner={isMe ? "outgoing" : "incoming"}
							data-message-failed={isFailed || undefined}
							className={cn(
								"max-w-full px-3.5 py-2 rounded-bubble text-[14.5px] relative transition-all duration-200 shadow-[var(--shape-shadow)]",
								isRevoked && "opacity-75 ring-1 ring-destructive/30",
								// As wide as the picture, so a caption wraps to it instead of widening the bubble.
								isImage && isMedia && "w-[340px] max-w-full",
								isMe
									? cn(
										"bg-[#dcf8c6] dark:bg-[#005c4b] text-[#303030] dark:text-[#e9edef] rounded-tr-none",
										message.isAutomatic && "bg-[#ebf5ff] dark:bg-[#1a2d4d]",
										isPending && "opacity-70",
										isFailed && "bg-destructive text-destructive-foreground"
									)
									: cn(
										"bg-white dark:bg-[#202c33] text-[#303030] dark:text-[#e9edef] rounded-tl-none",
										message.isAutomatic && "bg-[#f0f2f5] dark:bg-[#111b21]",
									)
							)}
						>
								{isRevoked && (
									<div className="flex items-center gap-1 mb-1 text-[11px] italic text-destructive" title={`Deleted ${new Date(message.revokedAt!).toLocaleString()}`}>
										<Ban className="h-3 w-3" />
										<span>Deleted for everyone · kept here</span>
									</div>
								)}
								{message.forwarded && <ForwardedLabel />}
								{isViewOnce && <ViewOnceStrip meta={message.extra.viewOnce} type={message.type} />}
								{isPoll && message.extra?.poll && (
									<PollBubble poll={message.extra.poll} isMe={isMe} onVote={onVote} myVote={message.extra.poll.votes?.["me"]} />
								)}
								{isLocation && message.extra?.location && (
									<LocationBubble location={message.extra.location} getMediaUrl={getMediaUrl} />
								)}
								{isContact && message.extra?.contact && (
									<ContactBubble contact={message.extra.contact} />
								)}
								{message.type === "album" && message.extra?.album && (
									<AlbumBubble
										album={message.extra.album}
										caption={message.content}
										getMediaUrl={getMediaUrl}
										onOpenItem={(idx) => onOpenAlbum?.(message.extra.album, idx)}
									/>
								)}
								{message.type === "interactive" && message.extra?.interactive && (
									<InteractiveBubble
										interactive={message.extra.interactive}
										getMediaUrl={getMediaUrl}
										onQuickReply={onQuickReply}
									/>
								)}
								{isGif && isMedia && (
									<div className="mb-1 -mx-[14px] -mt-2 overflow-hidden relative z-10 w-full max-h-[360px] rounded-none bg-black/10">
										<LazyMedia
											type="video"
											src={getMediaUrl(message.mediaUrl)}
											className="w-full max-h-[360px] object-contain"
											controls={!isPending}
										/>
										{isPending && (
											<div className="absolute inset-0 bg-black/40 flex items-center justify-center">
												<div className="w-11 h-11 rounded-full bg-black/60 flex items-center justify-center">
													<Loader2 className="h-5 w-5 text-white animate-spin" />
												</div>
											</div>
										)}
									</div>
								)}
								{!isPoll && !isLocation && !isContact && message.extra?.linkPreview && (
									<LinkPreviewCard preview={message.extra.linkPreview} getMediaUrl={getMediaUrl} />
								)}
								{isImage && isMedia && (
							        <div className="mb-2 -mx-[14px] -mt-2 overflow-hidden relative z-10 w-[340px] max-w-[calc(100%+28px)] max-h-[360px] rounded-none bg-black/10 flex justify-center">
							                <LazyMedia										src={getMediaUrl(message.mediaUrl)}
										alt="Image"
										className={cn("block w-full h-auto max-h-[360px] object-contain object-center transition-transform duration-500", !isPending && "hover:scale-[1.02] cursor-zoom-in")}
										containerClassName="w-full h-auto min-h-0 bg-transparent"
										loading="lazy"
										onClick={(e) => {
											if (isPending) return
											e.stopPropagation()
											onImageClick(getMediaUrl(message.mediaUrl), e.currentTarget)
										}}
									/>
									{isPending && (
										<div className="absolute inset-0 bg-black/40 flex items-center justify-center">
											<div className="w-11 h-11 rounded-full bg-black/60 flex items-center justify-center">
												<Loader2 className="h-5 w-5 text-white animate-spin" />
											</div>
										</div>
									)}
								</div>
							)}
							{isVideo && isMedia && (
							        <div className="mb-2 -mx-[14px] -mt-2 overflow-hidden relative z-10 w-full h-[240px] rounded-none bg-black/10 flex items-center justify-center">
							                <LazyMedia 
							                        type="video"
							                        src={getMediaUrl(message.mediaUrl)} 
							                        className="w-full h-full object-contain" 
							                        controls={!isPending} 
							                />
											{isPending && (
												<div className="absolute inset-0 bg-black/40 flex items-center justify-center">
													<div className="w-11 h-11 rounded-full bg-black/60 flex items-center justify-center">
														<Loader2 className="h-5 w-5 text-white animate-spin" />
													</div>
												</div>
											)}
							        </div>
							)}
							                {isDocument && isMedia && (
							                        <div className={cn("flex flex-col gap-2 p-2 bg-black/5 dark:bg-white/5 rounded-none relative z-10 min-w-[200px] sm:min-w-[240px] max-w-[65vw] sm:max-w-[320px] -mx-[14px] -mt-2")}>
									<div className="flex items-center gap-3">
										<div className="w-10 h-10 bg-primary/10 rounded-lg flex items-center justify-center flex-shrink-0">
											{isPending ? <Loader2 className="h-5 w-5 text-primary animate-spin" /> : <FileText className="h-6 w-6 text-primary" />}
										</div>
										<div className="flex-1 min-w-0">
											<p className="text-xs font-bold truncate">{message.content || "Document"}</p>
											<p className="text-[10px] opacity-60 uppercase font-medium">
											        {isPending ? "Uploading..." : (message.content?.split('.').pop() || "File")}
											</p>
										</div>
									</div>
									{!isPending && (
									<div className="flex gap-2 mt-1 pt-2 border-t border-black/5 dark:border-white/10">
										<a
											href={getMediaUrl(message.mediaUrl)}
											target="_blank"
											rel="noopener noreferrer"
											className="flex-1 flex items-center justify-center gap-1.5 py-2 rounded-lg bg-primary/10 hover:bg-primary/20 text-[11px] font-bold text-primary transition-all active:scale-95"
										>
											<ExternalLink className="h-3.5 w-3.5" />
											Open
										</a>
										<button
											onClick={(e) => {
											        e.preventDefault()
											        const url = getMediaUrl(message.mediaUrl)
											        if (url && onDownload) onDownload(url, message.content || "document")
											}}
											className="flex-1 flex items-center justify-center gap-1.5 py-2 rounded-lg bg-black/5 dark:bg-white/5 hover:bg-black/10 dark:hover:bg-white/10 text-[11px] font-bold transition-all active:scale-95 cursor-pointer"
										>
											<Download className="h-3.5 w-3.5" />
											Save As
										</button>
									</div>
									)}
								</div>
							)}
							{isAudio && audioUrl && (
								isPending ? (
									<div className={cn(
										"flex items-center gap-2 py-1.5 pl-2.5 pr-3 -mx-[14px] -mt-2 rounded-full w-fit",
										isMe ? "bg-primary/10 text-primary" : "bg-black/5 dark:bg-white/5 text-muted-foreground"
									)}>
										<Loader2 className="h-3.5 w-3.5 animate-spin" />
										<span className="text-[11px] font-bold">Uploading...</span>
									</div>
								) : (
									<WAAudioPlayer
										src={getMediaUrl(audioUrl)!}
										isMe={isMe}
										type={message.type}
										messageId={message.id}
										avatarUrl={getAvatarUrl(message.from)}
									/>
								)
							)}
							{isAudio && !audioUrl && (
								<div className={cn(
									"flex items-center gap-2 py-1.5 pl-2 pr-3 -mx-[14px] -mt-2 rounded-full w-fit",
									isMe ? "bg-primary/10 text-primary" : "bg-black/5 dark:bg-white/5 text-muted-foreground"
								)}>
									<Mic className="h-3.5 w-3.5" />
									<span className="text-[11px] font-bold">Audio unavailable</span>
								</div>
							)}
								{message.extra?.ai && (
									<AIResponseBubble
										message={message}
										ai={message.extra.ai}
										getMediaUrl={getMediaUrl}
										onImageClick={onImageClick}
									/>
								)}
							{message.content && !message.extra?.ai && !["[Image]", "[Video]", "[Sticker]", "[Document]", "[Audio]", "[Voice Message]", "[GIF]", "[Lokasi]", "[Lokasi Langsung]", "[Kontak]", "[Sekali Lihat]", "[Album]", "[Interactive]"].includes(message.content) && !isDocument && !isAudio && !isPoll && !isLocation && !isContact && message.type !== "album" && message.type !== "interactive" && (
								        <div className={cn("break-words [word-break:break-word] leading-relaxed relative z-10", !isMarkdownContent(displayContent) && "whitespace-pre-wrap")}>{renderFormattedContent(displayContent)}</div>
							)}
							<>
								<div className={cn("flex items-center gap-1.5 mt-1 justify-end", "text-[10px] font-medium opacity-50 uppercase tracking-tight")}>
								{message.isAutomatic && (
									<div className={cn(
										"flex items-center gap-1 px-1.5 py-0.5 rounded-full",
										isMe ? "bg-indigo-500/10 text-indigo-600 dark:text-indigo-400" : "bg-primary/10 text-primary"
									)}>
										<Bot className="h-3 w-3" />
										<span className="font-bold text-[9px] tracking-wide">BOT</span>
									</div>
								)}
								{(message.extra?.edits?.length ?? 0) > 0 && (
									<Popover>
										<PopoverTrigger asChild>
											<button
												type="button"
												onClick={(e) => e.stopPropagation()}
												className="normal-case hover:underline underline-offset-2"
											>
												edited
											</button>
										</PopoverTrigger>
										<PopoverContent className="w-80 max-h-72 overflow-y-auto p-0 normal-case tracking-normal opacity-100 text-foreground" align="end">
											<div className="px-4 py-2.5 text-sm font-bold">Edit history</div>
											{[
												{ label: "Current", content: message.content, at: message.extra?.editedAt ?? message.timestamp },
												...[...(message.extra?.edits ?? [])].reverse().map((edit) => ({ label: "Earlier", content: edit.content, at: edit.timestamp })),
											].map((version, index) => (
												<div key={index} className="flex flex-col gap-1 border-t px-4 py-2.5">
													<div className="flex justify-between text-xs">
														<span className={cn("font-semibold", index === 0 ? "text-primary" : "text-muted-foreground")}>{version.label}</span>
														<span className="text-muted-foreground">{new Date(version.at).toLocaleString()}</span>
													</div>
													<p className="whitespace-pre-wrap break-words text-sm">{version.content}</p>
												</div>
											))}
										</PopoverContent>
									</Popover>
								)}
								{isPinned && <Pin className="h-3 w-3" aria-label="Pinned" />}
								{message.starred && <Star className="h-3 w-3 fill-current" aria-label="Starred" />}
								{message.extra?.disappearing && (
									<span title={disappearingLabel(message.extra.disappearing.expiresAt)} className="flex items-center">
										<Hourglass className="h-3 w-3" />
									</span>
								)}
								<span>{formatTime(message.timestamp)}</span>
								{isMe && (
									<span className="flex items-center ml-0.5">
										{isPending ? (
											<div className="w-2.5 h-2.5 border border-current/30 border-t-current rounded-full animate-spin" />
										) : isFailed ? (
											"!"
										) : (
											<div className="flex items-center">
												{message.status === "sent" ? (
													<svg width="16" height="16" viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg">
														<path d="M13.5 4.5L6.5 11.5L3 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
													</svg>
												) : (
													<div className="relative flex items-center">
														<svg
															width="16"
															height="16"
															viewBox="0 0 16 16"
															fill="none"
															xmlns="http://www.w3.org/2000/svg"
															className={cn(message.status === "read" ? "text-[#53bdeb]" : "text-current opacity-70")}
														>
															<path d="M13.5 4.5L6.5 11.5L3 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
														</svg>
														<svg
															width="16"
															height="16"
															viewBox="0 0 16 16"
															fill="none"
															xmlns="http://www.w3.org/2000/svg"
															className={cn("absolute left-[4px]", message.status === "read" ? "text-[#53bdeb]" : "text-current opacity-70")}
														>
															<path d="M13.5 4.5L6.5 11.5L3 8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
														</svg>
													</div>
												)}
											</div>
										)
										}</span>
								)}

								{isMe && !isSticker && !isRevoked && (
								        <div className="absolute top-1/2 -translate-y-1/2 -left-2 opacity-0 group-hover:opacity-100 transition-opacity hidden md:block z-20">										<Popover>
											<PopoverTrigger asChild>
												<Button variant="ghost" size="icon" className="h-6 w-6 text-muted-foreground hover:text-foreground bg-background/80 backdrop-blur-sm rounded-button shadow-sm">
													<MoreVertical className="h-3 w-3" />
												</Button>
											</PopoverTrigger>
											<PopoverContent className="w-auto p-1" align="start">
												<div className="flex flex-col">
													<button onClick={onReply} className="flex items-center gap-2 w-full p-2 hover:bg-muted rounded text-sm"><Reply className="h-4 w-4 text-primary" /><span>Reply</span></button>
													{canEdit && <button onClick={onEdit} className="flex items-center gap-2 w-full p-2 hover:bg-muted rounded text-sm"><Edit3 className="h-4 w-4 text-orange-500" /><span>Edit</span></button>}
													<button onClick={onDelete} className="flex items-center gap-2 w-full p-2 hover:bg-muted rounded text-sm text-destructive"><Trash2 className="h-4 w-4" /><span>Delete</span></button>
												</div>
											</PopoverContent>
										</Popover>
									</div>
								)}

								<Popover open={menuOpen} onOpenChange={(open) => { setMenuOpen(open); if (!open) setPinStep(false) }}>
									<PopoverTrigger asChild>
										<div className="absolute inset-0 z-0 cursor-context-menu" onContextMenu={(e) => { if (isSticker) return; e.preventDefault(); e.currentTarget.click(); }} />
									</PopoverTrigger>
									<PopoverContent className="w-48 p-1 shadow-xl border-border/40 backdrop-blur-xl bg-background/95" align={isMe ? "end" : "start"}>
										<div className="flex flex-col">
											<div className="flex items-center justify-between gap-0.5 px-1 py-1 border-b border-border/40 mb-1">
												{QUICK_REACTIONS.map((emoji) => {
													const mine = message.reactions?.some((r: any) => r.emoji === emoji && r.senders?.includes("me"))
													return (
														<button
															key={emoji}
															onClick={() => onReact?.(mine ? "" : emoji)}
															className={cn("p-1 text-[16px] rounded-full hover:bg-muted transition-transform hover:scale-125", mine && "bg-primary/15")}
														>
															{emoji}
														</button>
													)
												})}
											</div>
											<button onClick={onReply} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><Reply className="h-4 w-4 text-primary" /><span className="font-medium">Reply</span></button>
											<button onClick={() => { setMenuOpen(false); onStar?.() }} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><Star className={cn("h-4 w-4 text-primary", message.starred && "fill-current")} /><span className="font-medium">{message.starred ? "Unstar" : "Star"}</span></button>
											{pinStep ? (
												<div className="flex flex-col border-y border-border/40 my-1 py-1">
													<p className="px-2.5 py-1 text-xs text-muted-foreground">Pin for how long?</p>
													{PIN_DURATIONS.map((option) => (
														<button key={option.seconds} onClick={() => { setMenuOpen(false); onPin?.(option.seconds) }} className="flex items-center gap-3 w-full px-2.5 py-2 hover:bg-muted rounded-lg text-sm transition-colors"><span className="font-medium">{option.label}</span>{option.seconds === 604800 && <span className="ml-auto text-[10px] text-muted-foreground">default</span>}</button>
													))}
												</div>
											) : isPinned ? (
												<button onClick={() => { setMenuOpen(false); onPin?.(null) }} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><PinOff className="h-4 w-4 text-primary" /><span className="font-medium">Unpin</span></button>
											) : (
												<button onClick={() => setPinStep(true)} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><Pin className="h-4 w-4 text-primary" /><span className="font-medium">Pin</span></button>
											)}
											<button onClick={() => onForward?.()} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><Forward className="h-4 w-4 text-primary" /><span className="font-medium">Forward</span></button>
											<button onClick={() => {
												const picker = document.createElement("input")
												picker.type = "text"
												// Emoji quick-pick fallback via prompt
												const emoji = window.prompt("React with emoji:") || ""
												if (emoji.trim()) onReact?.(emoji.trim())
											}} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><SmilePlus className="h-4 w-4 text-primary" /><span className="font-medium">React…</span></button>
											{isMe && !isRevoked && (
												<>
													{canEdit && <button onClick={onEdit} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><Edit3 className="h-4 w-4 text-orange-500" /><span className="font-medium">Edit</span></button>}
													<button onClick={onDelete} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors text-destructive"><Trash2 className="h-4 w-4" /><span className="font-medium">Delete for everyone</span></button>
												</>
											)}
											{isMe && (
												<button onClick={onViewedBy} className="flex items-center gap-3 w-full p-2.5 hover:bg-muted rounded-lg text-sm transition-colors"><span className="w-4 text-center text-primary">✓✓</span><span className="font-medium">Message info</span></button>
											)}
										</div>
									</PopoverContent>
								</Popover>

								{!isMe && !isSticker && (
								        <div className="absolute top-1/2 -translate-y-1/2 -right-2 opacity-0 group-hover:opacity-100 transition-opacity hidden md:block z-20">										<Button variant="ghost" size="icon" onClick={onReply} className="h-6 w-6 text-muted-foreground hover:text-primary bg-background/80 backdrop-blur-sm rounded-button shadow-sm"><Reply className="h-3 w-3" /></Button>
									</div>
								)}
								</div>
							</>
						</div>
					)}
				</div>
			</div>
		</div>
	)
})

ChatMessageItem.displayName = "ChatMessageItem"
