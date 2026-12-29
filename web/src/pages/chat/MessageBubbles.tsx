import { useState } from "react"
import { MapPin, Phone, User, Download, Eye, ArrowRight, CircleDashed, Video, Mic, ExternalLink, Copy, Check, List, Reply, X, Play } from "lucide-react"
import { cn } from "@/lib/utils"
import type { LocationMeta, ContactMeta, LinkPreviewMeta, PollMeta, ReactionEntry, StatusReplyMeta, ViewOnceMeta, AlbumMeta, InteractiveMeta, InteractiveButtonMeta } from "@/lib/api"
import { LazyMedia } from "@/components/LazyMedia"

/** Row of emoji reaction chips shown under a bubble. */
export function ReactionChips({ reactions, isMe, onReact }: {
	reactions: ReactionEntry[]
	isMe: boolean
	onReact?: (emoji: string) => void
}) {
	if (!reactions?.length) return null
	return (
		<div className={cn("flex flex-wrap gap-1 -mt-1 mb-1 relative z-10", isMe ? "justify-end" : "justify-start")}>
			{reactions.map((r) => (
				<button
					key={r.emoji}
					onClick={(e) => {
						e.stopPropagation()
						onReact?.(r.emoji)
					}}
					className="flex items-center gap-1 px-1.5 py-0.5 rounded-full bg-black/5 dark:bg-white/10 text-[12px] border border-black/5 dark:border-white/10 hover:bg-black/10 dark:hover:bg-white/20 transition-colors"
				>
					<span>{r.emoji}</span>
					{r.senders?.length > 1 && <span className="text-[10px] font-bold opacity-70">{r.senders.length}</span>}
				</button>
			))}
		</div>
	)
}

/** "Forwarded" marker above the bubble content. */
export function ForwardedLabel() {
	return (
		<div className="flex items-center gap-1 text-[11px] italic opacity-60 mb-0.5">
			<ArrowRight className="h-3 w-3" />
			<span>Forwarded</span>
		</div>
	)
}

/** Poll bubble: question, clickable options with counts and a tally bar. */
export function PollBubble({ poll, isMe, onVote, myVote }: {
	poll: PollMeta
	isMe: boolean
	onVote?: (options: string[]) => void
	myVote?: string[]
}) {
	const votes = poll.votes || {}
	const counts: Record<string, number> = {}
	for (const opts of Object.values(votes)) {
		for (const o of opts) counts[o] = (counts[o] || 0) + 1
	}
	const total = Object.keys(votes).length
	const mySet = new Set(myVote || [])

	const toggle = (option: string) => {
		if (!onVote) return
		if (poll.multiSelect) {
			const next = new Set(mySet)
			if (next.has(option)) next.delete(option)
			else next.add(option)
			onVote([...next])
		} else {
			onVote(mySet.has(option) ? [] : [option])
		}
	}

	return (
		<div className="flex flex-col gap-2 min-w-0 sm:min-w-[260px] max-w-full">
			<p className="font-bold text-[14px] break-words">{poll.question}</p>
			<div className="flex flex-col gap-1.5">
				{poll.options?.map((opt) => {
					const count = counts[opt.name] || 0
					const pct = total > 0 ? Math.round((count / total) * 100) : 0
					const voted = mySet.has(opt.name)
					return (
						<button
							key={opt.name}
							onClick={(e) => {
								e.stopPropagation()
								toggle(opt.name)
							}}
							className="relative overflow-hidden text-left rounded-lg border border-black/10 dark:border-white/15 px-2.5 py-1.5 hover:border-primary/60 transition-colors"
						>
							<div
								className={cn("absolute inset-y-0 left-0", isMe ? "bg-black/10 dark:bg-white/15" : "bg-primary/15")}
								style={{ width: `${pct}%` }}
							/>
							<div className="relative flex items-center justify-between gap-3">
								<span className={cn("text-[13px] break-words", voted && "font-bold text-primary")}>
									{voted ? "● " : "○ "}{opt.name}
								</span>
								<span className="text-[11px] font-bold opacity-60 shrink-0">{count}</span>
							</div>
						</button>
					)
				})}
			</div>
			<p className="text-[11px] opacity-60">
				{total} voter{total === 1 ? "" : "s"}{poll.multiSelect ? " · select multiple" : ""}
			</p>
		</div>
	)
}

/** Location card with optional thumbnail and an open-in-Maps action. */
export function LocationBubble({ location, getMediaUrl }: {
	location: LocationMeta
	getMediaUrl: (url: string) => string
}) {
	const title = location.name || location.address || (location.live ? "Live location" : "Location")
	const mapsUrl = `https://www.google.com/maps?q=${location.latitude},${location.longitude}`
	return (
		<div className="flex flex-col gap-2 min-w-0 sm:min-w-[260px] max-w-full">
			{location.thumbnailUrl && (
				<div className="rounded-lg overflow-hidden">
					<LazyMedia
						src={getMediaUrl(location.thumbnailUrl)}
						alt="Location preview"
						className="w-full h-[120px] object-cover"
						containerClassName="w-full h-[120px]"
						loading="lazy"
					/>
				</div>
			)}
			<div className="flex items-center gap-2">
				<div className="w-9 h-9 rounded-full bg-primary/10 flex items-center justify-center shrink-0">
					<MapPin className="h-5 w-5 text-primary" />
				</div>
				<div className="min-w-0">
					<p className="text-[13px] font-bold truncate">{title}</p>
					<p className="text-[11px] opacity-60">
						{location.latitude.toFixed(5)}, {location.longitude.toFixed(5)}
						{location.live && " · live"}
					</p>
				</div>
			</div>
			<a
				href={mapsUrl}
				target="_blank"
				rel="noopener noreferrer"
				className="flex items-center justify-center gap-1.5 py-2 rounded-lg bg-primary/10 hover:bg-primary/20 text-[12px] font-bold text-primary transition-colors"
			>
				<MapPin className="h-3.5 w-3.5" />
				Open in Maps
			</a>
		</div>
	)
}

/** Extracts the first TEL number from a vCard string. */
function vcardPhone(vcard?: string): string {
	if (!vcard) return ""
	for (const line of vcard.split("\n")) {
		if (line.startsWith("TEL")) {
			const i = line.indexOf(":")
			if (i >= 0) return line.slice(i + 1).trim()
		}
	}
	return ""
}

/** Shared contact card(s) with a save-as-.vcf action for single contacts. */
export function ContactBubble({ contact }: { contact: ContactMeta }) {
	const contacts = contact.contacts?.length ? contact.contacts : [{ displayName: contact.displayName || "Contact" }]
	const saveVcard = (entry: { displayName: string; vcard?: string }) => {
		const vcard = entry.vcard || `BEGIN:VCARD\r\nVERSION:3.0\r\nFN:${entry.displayName}\r\nEND:VCARD\r\n`
		const blob = new Blob([vcard], { type: "text/vcard" })
		const url = URL.createObjectURL(blob)
		const a = document.createElement("a")
		a.href = url
		a.download = `${entry.displayName.replace(/[^\w\s-]/g, "") || "contact"}.vcf`
		a.click()
		URL.revokeObjectURL(url)
	}
	return (
		<div className="flex flex-col gap-2 min-w-0 sm:min-w-[260px] max-w-full">
			{contacts.map((c, i) => (
				<div key={i} className="flex items-center gap-3">
					<div className="w-10 h-10 rounded-full bg-primary/10 flex items-center justify-center shrink-0">
						<User className="h-5 w-5 text-primary" />
					</div>
					<div className="min-w-0 flex-1">
						<p className="text-[13px] font-bold truncate">{c.displayName}</p>
						{vcardPhone(c.vcard) && (
							<p className="text-[11px] opacity-60 flex items-center gap-1">
								<Phone className="h-3 w-3" />
								{vcardPhone(c.vcard)}
							</p>
						)}
					</div>
					{contacts.length === 1 && (
						<button
							onClick={(e) => {
								e.stopPropagation()
								saveVcard(c)
							}}
							className="p-2 rounded-button hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
							title="Save contact"
						>
							<Download className="h-4 w-4" />
						</button>
					)}
				</div>
			))}
		</div>
	)
}

/** Link preview card rendered above the text of messages carrying one. */
export function LinkPreviewCard({ preview, getMediaUrl }: {
	preview: LinkPreviewMeta
	getMediaUrl: (url: string) => string
}) {
	return (
		<a
			href={preview.url}
			target="_blank"
			rel="noopener noreferrer"
			onClick={(e) => e.stopPropagation()}
			className="flex gap-3 items-start rounded-xl overflow-hidden bg-black/5 dark:bg-white/5 mb-1 -mx-1 p-2 hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
		>
			{preview.thumbnailUrl && (
				<img
					src={getMediaUrl(preview.thumbnailUrl)}
					alt=""
					className="w-[68px] h-[68px] object-cover rounded-lg shrink-0"
					loading="lazy"
				/>
			)}
			<div className="min-w-0 flex flex-col">
				<span className="text-[12px] font-bold truncate">{preview.title || preview.url}</span>
				{preview.description && <span className="text-[11px] opacity-70 line-clamp-2">{preview.description}</span>}
				<span className="text-[10px] opacity-50 truncate mt-0.5">{preview.url}</span>
			</div>
		</a>
	)
}

/** Quote card for a message that answers a status; stands in for the usual reply quote. */
export function StatusReplyQuote({ reply, getMediaUrl }: {
	reply: StatusReplyMeta
	getMediaUrl: (url: string) => string
}) {
	return (
		<div className="mb-1 flex items-stretch gap-2 overflow-hidden rounded-lg border-l-4 border-primary bg-black/5 dark:bg-white/5 text-[12px] relative z-10 max-w-[65vw] sm:max-w-[320px]">
			<div className="min-w-0 flex-1 p-2">
				<p className="flex items-center gap-1 font-bold text-primary">
					<CircleDashed className="h-3 w-3" />
					Status
				</p>
				{reply.type === "text" ? (
					<p className="line-clamp-3 opacity-70 break-words">{reply.content || "Status"}</p>
				) : (
					<p className="flex items-center gap-1 opacity-70 truncate">
						{reply.type === "video" ? <Video className="h-3 w-3" /> : reply.type === "audio" ? <Mic className="h-3 w-3" /> : null}
						{reply.content || (reply.type === "image" ? "Photo" : reply.type === "video" ? "Video" : "Audio")}
					</p>
				)}
			</div>
			{reply.type === "image" && reply.mediaUrl && (
				<img src={getMediaUrl(reply.mediaUrl)} alt="" className="h-14 w-14 shrink-0 object-cover" loading="lazy" />
			)}
		</div>
	)
}

/** "View once" strip above view-once media; tracks opened state locally. */
export function ViewOnceStrip({ meta, type }: { meta: ViewOnceMeta; type: string }) {
	const [opened, setOpened] = useState(meta.viewed)
	return (
		<button
			onClick={(e) => {
				e.stopPropagation()
				setOpened(true)
			}}
			className="flex items-center gap-1.5 text-[11px] italic opacity-70 mb-1"
		>
			<Eye className="h-3 w-3" />
			{opened ? "Viewed" : `View once · ${type === "video" ? "video" : "photo"}`}
		</button>
	)
}

/** Album grid bubble (2, 3, or 4+ items with +N overlay). */
export function AlbumBubble({ album, caption, getMediaUrl, onOpenItem }: {
	album: AlbumMeta
	caption?: string
	getMediaUrl: (url: string) => string
	onOpenItem: (index: number) => void
}) {
	const items = album.items || []
	if (items.length === 0) {
		return <p className="text-[13px] opacity-60 italic">Loading album...</p>
	}
	const visible = items.slice(0, 4)
	const extraCount = items.length > 4 ? items.length - 4 : 0

	const renderTile = (item: typeof items[number], idx: number, className = "") => {
		const src = item.mediaType === "video"
			? getMediaUrl(item.thumbnail || item.mediaUrl)
			: getMediaUrl(item.mediaUrl)
		const isLastOverlay = idx === 3 && extraCount > 0
		return (
			<button
				key={item.msgId || idx}
				type="button"
				onClick={(e) => {
					e.stopPropagation()
					onOpenItem(idx)
				}}
				className={cn("relative overflow-hidden bg-black/15 group cursor-pointer focus:outline-none", className)}
			>
				{item.mediaType === "video" && !item.thumbnail ? (
					<video src={getMediaUrl(item.mediaUrl)} className="w-full h-full object-cover" muted />
				) : (
					<img src={src} alt={item.caption || "Album item"} className="w-full h-full object-cover group-hover:scale-105 transition-transform duration-300" loading="lazy" />
				)}
				{item.mediaType === "video" && (
					<div className="absolute inset-0 flex items-center justify-center bg-black/25">
						<div className="w-9 h-9 rounded-full bg-black/60 text-white flex items-center justify-center">
							<Play className="h-4 w-4 fill-current ml-0.5" />
						</div>
					</div>
				)}
				{isLastOverlay && (
					<div className="absolute inset-0 bg-black/55 flex items-center justify-center text-white text-xl font-bold">
						+{extraCount}
					</div>
				)}
			</button>
		)
	}

	return (
		<div className="flex flex-col gap-1.5 w-[260px] sm:w-[300px] max-w-full">
			{visible.length === 1 ? (
				<div className="rounded-lg overflow-hidden h-[200px]">
					{renderTile(visible[0], 0, "w-full h-full")}
				</div>
			) : visible.length === 2 ? (
				<div className="grid grid-cols-2 gap-1 rounded-lg overflow-hidden h-[170px]">
					{visible.map((it, i) => renderTile(it, i, "w-full h-full"))}
				</div>
			) : visible.length === 3 ? (
				<div className="grid grid-cols-2 grid-rows-2 gap-1 rounded-lg overflow-hidden h-[220px]">
					{renderTile(visible[0], 0, "row-span-2 w-full h-full")}
					{renderTile(visible[1], 1, "w-full h-full")}
					{renderTile(visible[2], 2, "w-full h-full")}
				</div>
			) : (
				<div className="grid grid-cols-2 grid-rows-2 gap-1 rounded-lg overflow-hidden h-[240px]">
					{visible.map((it, i) => renderTile(it, i, "w-full h-full"))}
				</div>
			)}
			{caption && caption !== "[Album]" && (
				<p className="text-[13.5px] whitespace-pre-wrap break-words leading-relaxed">{caption}</p>
			)}
		</div>
	)
}

/** Interactive NativeFlow / Carousel message bubble. */
export function InteractiveBubble({ interactive, getMediaUrl, onQuickReply }: {
	interactive: InteractiveMeta
	getMediaUrl: (url: string) => string
	onQuickReply?: (text: string) => void
}) {
	const [copiedKey, setCopiedKey] = useState<string | null>(null)
	const [listModalBtn, setListModalBtn] = useState<InteractiveButtonMeta | null>(null)

	const handleCopy = (code: string, key: string) => {
		if (!code) return
		navigator.clipboard?.writeText(code).catch(() => {})
		setCopiedKey(key)
		setTimeout(() => setCopiedKey((prev) => (prev === key ? null : prev)), 1800)
	}

	const renderActionButton = (btn: InteractiveButtonMeta, idx: number, keyPrefix = "b") => {
		const key = `${keyPrefix}-${idx}`
		if (btn.type === "cta_url") {
			return (
				<a
					key={key}
					href={btn.url || "#"}
					target="_blank"
					rel="noopener noreferrer"
					onClick={(e) => e.stopPropagation()}
					className="flex items-center justify-center gap-1.5 w-full py-2 px-3 rounded-lg bg-black/5 dark:bg-white/10 hover:bg-black/10 dark:hover:bg-white/15 text-[13px] font-semibold text-primary transition-colors"
				>
					<ExternalLink className="h-3.5 w-3.5 shrink-0" />
					<span className="truncate">{btn.text}</span>
				</a>
			)
		}
		if (btn.type === "cta_copy") {
			const copied = copiedKey === key
			return (
				<button
					key={key}
					type="button"
					onClick={(e) => {
						e.stopPropagation()
						handleCopy(btn.copyCode || "", key)
					}}
					className="flex items-center justify-center gap-1.5 w-full py-2 px-3 rounded-lg bg-black/5 dark:bg-white/10 hover:bg-black/10 dark:hover:bg-white/15 text-[13px] font-semibold text-primary transition-colors"
				>
					{copied ? <Check className="h-3.5 w-3.5 shrink-0 text-emerald-500" /> : <Copy className="h-3.5 w-3.5 shrink-0" />}
					<span className="truncate">{copied ? "Copied!" : btn.text}</span>
				</button>
			)
		}
		if (btn.type === "single_select") {
			return (
				<button
					key={key}
					type="button"
					onClick={(e) => {
						e.stopPropagation()
						setListModalBtn(btn)
					}}
					className="flex items-center justify-center gap-1.5 w-full py-2 px-3 rounded-lg bg-black/5 dark:bg-white/10 hover:bg-black/10 dark:hover:bg-white/15 text-[13px] font-semibold text-primary transition-colors"
				>
					<List className="h-3.5 w-3.5 shrink-0" />
					<span className="truncate">{btn.text || "View menu"}</span>
				</button>
			)
		}
		return (
			<button
				key={key}
				type="button"
				onClick={(e) => {
					e.stopPropagation()
					onQuickReply?.(btn.id || btn.text)
				}}
				className="flex items-center justify-center gap-1.5 w-full py-2 px-3 rounded-lg bg-black/5 dark:bg-white/10 hover:bg-black/10 dark:hover:bg-white/15 text-[13px] font-semibold text-primary transition-colors"
			>
				<Reply className="h-3.5 w-3.5 shrink-0" />
				<span className="truncate">{btn.text}</span>
			</button>
		)
	}

	return (
		<div className="flex flex-col gap-2 min-w-0 sm:min-w-[230px] max-w-full sm:max-w-[340px]">
			{interactive.headerMediaUrl && (
				<div className="rounded-lg overflow-hidden bg-black/10 max-h-[200px]">
					{interactive.headerMediaType === "video" ? (
						<LazyMedia type="video" src={getMediaUrl(interactive.headerMediaUrl)} className="w-full max-h-[200px] object-cover" controls />
					) : (
						<LazyMedia src={getMediaUrl(interactive.headerMediaUrl)} className="w-full max-h-[200px] object-cover" />
					)}
				</div>
			)}
			{interactive.headerTitle && (
				<p className="font-bold text-[14px] break-words">{interactive.headerTitle}</p>
			)}
			{interactive.body && (
				<p className="text-[14px] whitespace-pre-wrap break-words leading-relaxed">{interactive.body}</p>
			)}
			{interactive.footer && (
				<p className="text-[11.5px] opacity-65 break-words">{interactive.footer}</p>
			)}

			{interactive.kind === "carousel" && interactive.cards && interactive.cards.length > 0 && (
				<div className="flex gap-2.5 overflow-x-auto pb-1 -mx-1 px-1 snap-x">
					{interactive.cards.map((card, ci) => (
						<div
							key={ci}
							className="snap-start shrink-0 w-[230px] rounded-xl border border-black/10 dark:border-white/15 bg-black/[0.03] dark:bg-white/[0.04] overflow-hidden flex flex-col"
						>
							{card.headerMediaUrl && (
								<div className="h-[130px] w-full bg-black/10 overflow-hidden">
									{card.headerMediaType === "video" ? (
										<video src={getMediaUrl(card.headerMediaUrl)} className="w-full h-full object-cover" muted controls />
									) : (
										<img src={getMediaUrl(card.headerMediaUrl)} alt={card.title || "Card"} className="w-full h-full object-cover" loading="lazy" />
									)}
								</div>
							)}
							<div className="p-2.5 flex-1 flex flex-col gap-1">
								{card.title && <p className="font-bold text-[13px] leading-snug">{card.title}</p>}
								{card.body && <p className="text-[12.5px] opacity-85 whitespace-pre-wrap break-words">{card.body}</p>}
								{card.footer && <p className="text-[11px] opacity-60">{card.footer}</p>}
							</div>
							{card.buttons && card.buttons.length > 0 && (
								<div className="p-2 pt-0 flex flex-col gap-1.5 border-t border-black/5 dark:border-white/10 mt-auto">
									{card.buttons.map((b, bi) => renderActionButton(b, bi, `c${ci}`))}
								</div>
							)}
						</div>
					))}
				</div>
			)}

			{interactive.buttons && interactive.buttons.length > 0 && (
				<div className="flex flex-col gap-1.5 pt-1.5 border-t border-black/10 dark:border-white/10">
					{interactive.buttons.map((btn, idx) => renderActionButton(btn, idx, "m"))}
				</div>
			)}

			{listModalBtn && (
				<div
					className="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
					onClick={(e) => {
						e.stopPropagation()
						setListModalBtn(null)
					}}
				>
					<div
						className="bg-background text-foreground rounded-2xl border border-border shadow-xl w-full max-w-sm max-h-[75vh] flex flex-col overflow-hidden"
						onClick={(e) => e.stopPropagation()}
					>
						<div className="flex items-center justify-between px-4 py-3 border-b border-border">
							<p className="font-bold text-sm truncate">{listModalBtn.text || "View menu"}</p>
							<button type="button" onClick={() => setListModalBtn(null)} className="p-1 rounded-lg hover:bg-muted">
								<X className="h-4 w-4" />
							</button>
						</div>
						<div className="overflow-y-auto p-3 flex flex-col gap-3">
							{(listModalBtn.sections || []).map((sec, si) => (
								<div key={si} className="flex flex-col gap-1">
									{sec.title && (
										<p className="text-[11px] font-bold uppercase tracking-wider text-muted-foreground px-2">{sec.title}</p>
									)}
									{sec.rows.map((row, ri) => (
										<button
											key={row.id || ri}
											type="button"
											onClick={() => {
												setListModalBtn(null)
												onQuickReply?.(row.id || row.title)
											}}
											className="text-left px-3 py-2 rounded-lg hover:bg-muted transition-colors flex flex-col gap-0.5"
										>
											<span className="text-sm font-medium">{row.title}</span>
											{row.description && <span className="text-xs text-muted-foreground">{row.description}</span>}
										</button>
									))}
								</div>
							))}
						</div>
					</div>
				</div>
			)}
		</div>
	)
}
