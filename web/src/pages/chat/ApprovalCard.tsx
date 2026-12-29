import { useEffect, useMemo, useRef, useState } from "react"
import {
	AlertTriangle,
	ChevronLeft,
	ChevronRight,
	Globe,
	Image as ImageIcon,
	Monitor,
	Plug,
	Shield,
	Smartphone,
} from "lucide-react"
import { toast } from "sonner"
import { api, type BotApproval, type Chat } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useChatStore } from "@/stores/chatStore"
import {
	APPROVAL_GUARD_MS,
	DENY_ONLY_NOTE,
	NO_OPTIONS_NOTE,
	approvalButtonsEnabled,
	approvalGuardKey,
	approvalSecondaryQuestion,
	approvalStatusNote,
	approvalTitle,
	formatApprovalExpiry,
	formatApprovalSize,
	isAllowKind,
	isClickGuarded,
	isDenyKind,
	replaceAssistant,
	sortApprovalOptions,
} from "./approvalHelpers"

interface ApprovalCardProps {
	chat: Chat
}

function PayloadIcon({ payloadType }: { payloadType?: string }) {
	const className = "h-4 w-4 shrink-0 text-[var(--approval-primary-icon,var(--primary))]"
	switch (payloadType) {
		case "connector":
			return <Plug className={className} />
		case "network":
			return <Globe className={className} />
		case "device":
			return <Smartphone className={className} />
		case "browser_action":
		case "browser_task_confirmation":
			return <Monitor className={className} />
		case "outgoing_media":
			return <ImageIcon className={className} />
		default:
			return <Shield className={className} />
	}
}

export function ApprovalCard({ chat }: ApprovalCardProps) {
	const allApprovals = useChatStore((s) => s.approvals)
	const approvals = useMemo(
		() => allApprovals.filter((a) => a.chatId === chat.id),
		[allApprovals, chat.id],
	)
	const [index, setIndex] = useState(0)
	const [guarded, setGuarded] = useState(true)
	const [hasMoreBelow, setHasMoreBelow] = useState(false)
	const lastGuardKeyRef = useRef("")
	const guardSinceRef = useRef<number | null>(null)
	const guardTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
	const scrollRef = useRef<HTMLDivElement | null>(null)

	const safeIndex = approvals.length === 0 ? 0 : Math.min(index, approvals.length - 1)
	const approval: BotApproval | undefined = approvals[safeIndex]
	const guardKey = approval ? approvalGuardKey(approval) : ""

	const checkScrollMore = () => {
		const el = scrollRef.current
		if (!el) {
			setHasMoreBelow(false)
			return
		}
		setHasMoreBelow(el.scrollHeight > el.clientHeight + 2 && el.scrollTop + el.clientHeight < el.scrollHeight - 2)
	}

	useEffect(() => {
		checkScrollMore()
		const el = scrollRef.current
		if (!el || typeof ResizeObserver === "undefined") return
		const observer = new ResizeObserver(checkScrollMore)
		observer.observe(el)
		return () => observer.disconnect()
	}, [guardKey, approval?.state, approval?.error])

	useEffect(() => {
		if (!approval) {
			setIndex(0)
			lastGuardKeyRef.current = ""
			guardSinceRef.current = null
			if (guardTimerRef.current) {
				clearTimeout(guardTimerRef.current)
				guardTimerRef.current = null
			}
			return
		}
		if (lastGuardKeyRef.current === guardKey) return
		lastGuardKeyRef.current = guardKey
		guardSinceRef.current = Date.now()
		setGuarded(true)
		if (guardTimerRef.current) clearTimeout(guardTimerRef.current)
		guardTimerRef.current = setTimeout(() => {
			guardTimerRef.current = null
			setGuarded(false)
		}, APPROVAL_GUARD_MS + 20)
	}, [approval, guardKey])

	useEffect(() => {
		return () => {
			if (guardTimerRef.current) clearTimeout(guardTimerRef.current)
		}
	}, [])

	if (!approval) return null

	const assistantName = chat.name?.trim() || "Muse"
	const total = approvals.length
	const title = approvalTitle(approval, assistantName)
	const secondaryQuestion = approvalSecondaryQuestion(approval, assistantName)
	const statusNote = approvalStatusNote(approval)
	const expiryText = formatApprovalExpiry(approval.expiresAtMs)
	const orderedOptions = sortApprovalOptions(approval.options)
	const isGuardPendingNow =
		lastGuardKeyRef.current !== guardKey || isClickGuarded(guardSinceRef.current, Date.now())
	const buttonsActive = approvalButtonsEnabled(approval) && !guarded && !isGuardPendingNow

	const summaryLines = [
		approval.summaryTitle,
		approval.purposeSummary,
		approval.scopeSummary,
		approval.reviewText,
		approval.richExplanation,
		approval.permissionCaption,
	].filter((line): line is string => Boolean(line && line.trim().length > 0))

	const hostLine = [approval.method, approval.host].filter(Boolean).join(" ").trim()

	const handleDecision = async (kind: string, alwaysScope: string, allow: boolean) => {
		if (
			!approvalButtonsEnabled(approval) ||
			lastGuardKeyRef.current !== guardKey ||
			isClickGuarded(guardSinceRef.current, Date.now())
		) {
			return
		}
		try {
			await api.decideApproval(approval.approvalId, {
				decision: kind,
				...(alwaysScope ? { alwaysScope } : {}),
				...(approval.editableMessageAvailable && allow
					? { messageRevision: approval.messageRevision }
					: {}),
			})
			// Let bot_approval WS events drive state transitions so a late
			// HTTP response can never overwrite "sent"/"settled" or revive a removed card.
		} catch (error) {
			toast.error(error instanceof Error ? error.message : "Failed to decide approval")
		}
	}

	return (
		<div className="mx-3 mb-2 rounded-card border border-border bg-popover p-3 shadow-sm shrink-0">
			<div className="flex flex-col gap-2">
				<div className="flex items-center justify-between gap-2">
					<div className="flex min-w-0 flex-1 items-center gap-2">
						<PayloadIcon payloadType={approval.payloadType} />
						<p className="min-w-0 flex-1 whitespace-pre-wrap break-words text-sm font-bold text-foreground">{title}</p>
					</div>
					{total > 1 && (
						<div className="flex shrink-0 items-center gap-1">
							<button
								type="button"
								aria-label="Previous approval"
								disabled={safeIndex === 0}
								onClick={() => setIndex((i) => Math.max(0, i - 1))}
								className={cn(
									"rounded-md p-1 text-foreground hover:bg-muted disabled:opacity-40 disabled:hover:bg-transparent",
								)}
							>
								<ChevronLeft className="h-3.5 w-3.5" />
							</button>
							<span className="text-xs text-muted-foreground tabular-nums">
								{safeIndex + 1} of {total}
							</span>
							<button
								type="button"
								aria-label="Next approval"
								disabled={safeIndex + 1 >= total}
								onClick={() => setIndex((i) => Math.min(total - 1, i + 1))}
								className={cn(
									"rounded-md p-1 text-foreground hover:bg-muted disabled:opacity-40 disabled:hover:bg-transparent",
								)}
							>
								<ChevronRight className="h-3.5 w-3.5" />
							</button>
						</div>
					)}
				</div>

				{statusNote && (
					<p
						className={cn(
							"text-xs font-medium",
							approval.state === "expired" || Boolean(approval.error)
								? "text-[var(--approval-danger-text,var(--destructive))]"
								: "text-muted-foreground",
						)}
					>
						{statusNote}
					</p>
				)}

				<div className="relative">
				<div
					ref={scrollRef}
					onScroll={checkScrollMore}
					className="flex max-h-[220px] flex-col gap-1.5 overflow-y-auto pr-1 text-xs"
				>
					{secondaryQuestion && (
						<p className="whitespace-pre-wrap break-words text-xs font-medium text-foreground">
							{secondaryQuestion}
						</p>
					)}
					{approval.attentionLabel && (
						<div className="flex items-center gap-1.5 rounded-button bg-destructive/12 px-2.5 py-1 text-[var(--approval-danger-attention,var(--destructive))]">
							<AlertTriangle className="h-3.5 w-3.5 shrink-0" />
							<span className="font-medium">{approval.attentionLabel}</span>
						</div>
					)}

					{summaryLines.map((line, i) => (
						<p key={i} className="whitespace-pre-wrap break-words text-foreground/90">
							{replaceAssistant(line, assistantName)}
						</p>
					))}

					{(hostLine || approval.policySubject) && (
						<div className="flex flex-col gap-0.5">
							{hostLine && (
								<p className="break-all font-mono text-xs text-foreground">{hostLine}</p>
							)}
							{approval.policySubject && (
								<p className="break-words text-xs text-muted-foreground">
									{approval.policySubject}
								</p>
							)}
						</div>
					)}

					{approval.payloadPreview && (
						<pre className="w-full whitespace-pre-wrap break-words rounded-md bg-muted/50 px-2.5 py-1.5 font-mono text-xs text-foreground">
							{approval.payloadPreview}
						</pre>
					)}

					{(approval.detailRows ?? []).map((row, i) => (
						<div key={i} className="flex items-start gap-2">
							<span className="w-[110px] shrink-0 break-words text-muted-foreground">
								{row.label}
							</span>
							<span className="min-w-0 flex-1 break-words text-foreground">{row.value}</span>
						</div>
					))}

					{(approval.previewBlocks ?? []).map((blk, bi) => (
						<div
							key={bi}
							className="flex w-full flex-col gap-1 rounded-md bg-muted/35 px-2.5 py-1.5"
						>
							{blk.label && (
								<span className="text-[10.5px] font-bold text-muted-foreground">{blk.label}</span>
							)}
							{blk.type === "text" && blk.text && (
								<p className="whitespace-pre-wrap break-words text-foreground">{blk.text}</p>
							)}
							{blk.type === "fields" &&
								(blk.rows ?? []).map((row, ri) => (
									<div key={ri} className="flex items-start gap-2">
										<span className="w-[100px] shrink-0 break-words text-muted-foreground">
											{row.label}
										</span>
										<span className="min-w-0 flex-1 break-words text-foreground">{row.value}</span>
									</div>
								))}
							{blk.type === "list" &&
								(blk.items ?? []).map((item, ii) => (
									<p key={ii} className="break-words text-foreground">
										• {item}
									</p>
								))}
							{blk.type === "links" &&
								(blk.links ?? []).map((link, li) => (
									<p key={li} className="break-all text-foreground">
										{link.label ? `${link.label}: ${link.url}` : link.url}
									</p>
								))}
							{blk.type === "attachments" &&
								(blk.attachments ?? []).map((att, ai) => {
									const sz = formatApprovalSize(att.sizeBytes)
									const line = sz
										? `${att.fileName ?? ""} (${att.kind ?? ""}, ${sz})`
										: `${att.fileName ?? ""} (${att.kind ?? ""})`
									return (
										<p key={ai} className="break-words text-foreground">
											{line}
										</p>
									)
								})}
						</div>
					))}

					{approval.denyOnly ? (
						<div className="w-full rounded-md bg-destructive/10 px-2.5 py-1.5 text-foreground">
							{DENY_ONLY_NOTE}
						</div>
					) : orderedOptions.length === 0 && approval.state === "pending" ? (
						<div className="w-full rounded-md bg-muted/45 px-2.5 py-1.5 text-foreground">
							{NO_OPTIONS_NOTE}
						</div>
					) : null}

					{approval.footer && (
						<p className="text-[11px] text-muted-foreground">{approval.footer}</p>
					)}

					{expiryText && <p className="text-[11px] text-muted-foreground">{expiryText}</p>}
				</div>
				{hasMoreBelow && (
					<div
						aria-hidden="true"
						className="pointer-events-none absolute inset-x-0 bottom-0 h-7 bg-gradient-to-t from-popover to-transparent"
					/>
				)}
				</div>
				{hasMoreBelow && (
					<p className="text-[11px] font-medium text-muted-foreground">Scroll to read more</p>
				)}

				{orderedOptions.length > 0 && (
					<div className="flex flex-wrap items-center gap-2 pt-0.5">
						{orderedOptions.map((opt, oi) => {
							const deny = isDenyKind(opt.kind)
							const allow = isAllowKind(opt.kind)
							return (
								<button
									key={`${approval.approvalId}-${oi}`}
									type="button"
									disabled={!buttonsActive}
									onClick={() => handleDecision(opt.kind, opt.alwaysScope ?? "", allow)}
									className={cn(
										"rounded-button border px-3 py-1.5 text-xs font-semibold transition-colors",
										deny
											? "border-[var(--approval-danger-btn,var(--destructive))]/40 bg-destructive/15 text-[var(--approval-danger-btn,var(--destructive))] hover:bg-destructive/22 disabled:border-[var(--approval-danger-btn,var(--destructive))]/18 disabled:bg-destructive/6 disabled:opacity-50"
											: allow
												? "border-[var(--approval-primary-btn,var(--primary))]/40 bg-primary/15 text-[var(--approval-primary-btn,var(--primary))] hover:bg-primary/22 disabled:border-[var(--approval-primary-btn,var(--primary))]/18 disabled:bg-primary/6 disabled:opacity-50"
												: "border-border bg-muted/60 text-foreground hover:bg-muted disabled:border-border/50 disabled:bg-muted/30 disabled:text-foreground/50",
										buttonsActive ? "cursor-pointer" : "cursor-not-allowed",
									)}
								>
									{opt.labelText}
								</button>
							)
						})}
					</div>
				)}
			</div>
		</div>
	)
}
