import { useEffect, useRef, useState } from "react"
import { Globe, Loader2 } from "lucide-react"
import type { AIBlock, AIResponseMeta, Message } from "@/lib/api"
import { isSafeHttpUrl } from "@/lib/api"
import { LazyMedia } from "@/components/LazyMedia"
import { cn } from "@/lib/utils"
import {
	REVEAL_STEP_MS,
	sliceAIBlocks,
	stepRevealWord,
	totalRevealChars,
	updateStreamReveal,
	type StreamRevealState,
} from "./aiReveal"
import { AICodeBlock, RenderMarkdown } from "./renderMd"

const ACTIVE_STREAM_WINDOW_MS = 120_000

function prefersReducedMotion(): boolean {
	if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false
	return window.matchMedia("(prefers-reduced-motion: reduce)").matches
}

function sourceHost(url: string): string {
	try {
		return new URL(url).hostname.replace(/^www\./, "")
	} catch {
		return url
	}
}

export function AIResponseBubble({
	message,
	ai,
	getMediaUrl,
	onImageClick,
}: {
	message: Message
	ai: AIResponseMeta
	getMediaUrl: (url: string | undefined) => string | undefined
	onImageClick: (url: string, target?: HTMLElement | null, messageId?: string, isSticker?: boolean) => void
}) {
	const isActivelyStreaming = Boolean(ai.streaming && !ai.final && Date.now() - message.timestamp < ACTIVE_STREAM_WINDOW_MS)
	const hasActiveStatus = ai.blocks?.some((b) => b.type === "status" && b.inProgress)
	const blocks = ai.blocks || []
	const fullChars = totalRevealChars(blocks)
	const revealRef = useRef<{ id: string; state: StreamRevealState | null }>({ id: message.id, state: null })
	if (revealRef.current.id !== message.id) {
		revealRef.current = { id: message.id, state: null }
	}
	const reduced = prefersReducedMotion()
	const nextReveal = updateStreamReveal(revealRef.current.state, fullChars, isActivelyStreaming, reduced)
	revealRef.current.state = nextReveal
	const [, setRevealTick] = useState(0)

	useEffect(() => {
		const cur = revealRef.current.state
		if (!cur || cur.finished || cur.shownChars >= fullChars || reduced) return
		const timer = setTimeout(() => {
			const state = revealRef.current.state
			if (!state || state.finished) return
			const stepped = stepRevealWord(blocks, state.shownChars)
			revealRef.current.state = { ...state, shownChars: stepped }
			setRevealTick((n) => n + 1)
		}, REVEAL_STEP_MS)
		return () => clearTimeout(timer)
	})

	if (blocks.length === 0) {
		if (isActivelyStreaming) {
			return (
				<div className="relative z-10 flex items-center gap-2 py-0.5 text-xs italic opacity-70">
					<Loader2 className="h-3.5 w-3.5 animate-spin text-primary" />
					<span>Thinking...</span>
				</div>
			)
		}
		return (
			<div className="relative z-10 text-sm italic opacity-70">
				{message.content?.trim() || "[AI response]"}
			</div>
		)
	}

	const visibleBlocks = nextReveal.finished || nextReveal.shownChars >= fullChars
		? blocks
		: sliceAIBlocks(blocks, nextReveal.shownChars)

	const renderBlock = (block: AIBlock, idx: number) => {
		switch (block.type) {
			case "markdown":
				return (
					<div key={idx} className="w-full min-w-0 select-text">
						<RenderMarkdown content={block.text || ""} untrusted />
					</div>
				)
			case "code":
				return <AICodeBlock key={idx} language={block.language} code={block.code || ""} />
			case "table": {
				const rows = block.rows || []
				if (rows.length === 0) return null
				return (
					<div key={idx} className="w-full overflow-x-auto rounded-[var(--shape-radius-card,10px)] border border-border/60">
						<table className="w-full border-collapse text-xs">
							<tbody>
								{rows.map((row, ri) => (
									<tr key={ri} className={cn(ri > 0 && "border-t border-border/40", row.isHeader && "bg-muted/55")}>
										{row.cells.map((cell, ci) =>
											row.isHeader ? (
												<th key={ci} className={cn("px-2.5 py-1.5 text-left font-bold min-w-[88px]", ci > 0 && "border-l border-border/35")}>
													{cell}
												</th>
											) : (
												<td key={ci} className={cn("px-2.5 py-1.5 min-w-[88px]", ci > 0 && "border-l border-border/35")}>
													{cell}
												</td>
											)
										)}
									</tr>
								))}
							</tbody>
						</table>
					</div>
				)
			}
			case "latex":
				return (
					<pre
						key={idx}
						className="w-full min-w-0 overflow-x-auto rounded-[var(--shape-radius-card,10px)] border border-border/50 bg-muted/35 px-3 py-2 font-mono text-xs"
					>
						{block.latex || ""}
					</pre>
				)
			case "images": {
				const images = block.images || []
				if (images.length === 0) return null
				const single = images.length === 1
				return (
					<div key={idx} className={cn("flex flex-wrap gap-2 max-w-full", single ? "max-w-[min(280px,100%)]" : "max-w-[min(380px,100%)]")}>
						{images.map((image, ii) => {
							const localPath = image.url && (image.url.startsWith("/media/") || image.url.startsWith("/api/media/"))
								? getMediaUrl(image.url)
								: undefined
							if (localPath) {
								return (
									<div
										key={ii}
										className={cn(
											"overflow-hidden rounded-[var(--shape-radius-card,10px)] bg-muted/35 cursor-zoom-in max-w-full",
											single ? "w-[280px] aspect-[4/3]" : "w-[180px] aspect-[9/7]"
										)}
										onClick={(e) => {
											e.stopPropagation()
											onImageClick(localPath, e.currentTarget, message.id, false)
										}}
									>
										<LazyMedia
											src={localPath}
											alt="AI generated image"
											className="w-full h-full object-cover"
											containerClassName="w-full h-full bg-transparent"
											loading="lazy"
										/>
									</div>
								)
							}
							const isGenerating = image.status === "GENERATING"
							const label = isGenerating
								? image.statusText?.trim() || "Generating image..."
								: "Image unavailable"
							return (
								<div
									key={ii}
									className={cn(
										"flex items-center justify-center gap-2 rounded-[var(--shape-radius-card,10px)] bg-muted/40 px-3 h-[72px] text-xs italic opacity-70 max-w-full",
										single ? "w-[280px]" : "w-[180px]"
									)}
								>
									{isGenerating && <Loader2 className="h-3.5 w-3.5 animate-spin text-primary" />}
									<span>{label}</span>
								</div>
							)
						})}
					</div>
				)
			}
			case "sources": {
				const valid = (block.sources || []).filter((s) => isSafeHttpUrl(s.url))
				if (valid.length === 0) return null
				return (
					<div key={idx} className="flex flex-col gap-1.5 pt-1">
						<span className="text-[11px] font-bold opacity-70">Sources</span>
						<div className="flex flex-col gap-1.5">
							{valid.map((src, si) => {
								const label = src.name?.trim() || sourceHost(src.url)
								const sub = src.subtitle?.trim() || sourceHost(src.url)
								return (
									<a
										key={si}
										href={src.url}
										target="_blank"
										rel="noopener noreferrer"
										onClick={(e) => e.stopPropagation()}
										className="flex items-center gap-2 rounded-[var(--shape-radius-button,8px)] border border-border/45 bg-muted/35 px-2.5 py-1.5 hover:bg-muted/75 transition-colors min-w-0"
									>
										<Globe className="h-3.5 w-3.5 shrink-0 text-primary" />
										<div className="flex flex-col min-w-0 flex-1">
											<span className="text-xs font-medium truncate">{label}</span>
											<span className="text-[10.5px] opacity-65 truncate">{sub}</span>
										</div>
									</a>
								)
							})}
						</div>
					</div>
				)
			}
			case "status": {
				const spinning = Boolean(block.inProgress && isActivelyStreaming)
				return (
					<div key={idx} className="flex items-center gap-2 py-0.5 text-xs italic opacity-70">
						{spinning && <Loader2 className="h-3.5 w-3.5 animate-spin text-primary" />}
						<span>{block.title?.trim() || "Thinking..."}</span>
					</div>
				)
			}
			case "divider":
				return <hr key={idx} className="border-t border-border/50 my-0.5" />
			default:
				return null
		}
	}

	return (
		<div className="relative z-10 flex w-full min-w-0 max-w-[480px] flex-col gap-2.5 select-text">
			{visibleBlocks.map(renderBlock)}
			{isActivelyStreaming && !hasActiveStatus && (
				<div className="flex items-center gap-2 py-0.5 text-xs italic opacity-70">
					<Loader2 className="h-3.5 w-3.5 animate-spin text-primary" />
					<span>Writing...</span>
				</div>
			)}
		</div>
	)
}
