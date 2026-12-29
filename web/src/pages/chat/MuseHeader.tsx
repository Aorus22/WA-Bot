import { useState } from "react"
import { Archive, ChevronLeft, ChevronRight, MoreVertical, Pin, Search, Sparkles, User, VolumeX } from "lucide-react"
import { toast } from "sonner"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { api, type Chat } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useChatStore } from "@/stores/chatStore"
import { chatTitle } from "./communityList"
import { museProfileLabel, type MuseHeaderBackdrop, type MuseHeaderLayout } from "./museProfile"

interface MuseHeaderProps {
	chat: Chat
	avatarUrl?: string
	liveStatus: string | null
	layout: MuseHeaderLayout
	backdrop: MuseHeaderBackdrop
	onBack?: () => void
	onOpenInfo: () => void
	onOpenSearch: () => void
}

/**
 * Floating (or clipped-above on transparent themes) Muse header over the top
 * of the message list (~176 px full, 64 px compact in very short windows).
 * Empty space carries `pointer-events-none` so clicks and scrolling pass
 * straight through to messages beneath.
 */
export function MuseHeader({
	chat,
	avatarUrl,
	liveStatus,
	layout,
	backdrop: backdropMode,
	onBack,
	onOpenInfo,
	onOpenSearch,
}: MuseHeaderProps) {
	const [menuOpen, setMenuOpen] = useState(false)
	const [showMute, setShowMute] = useState(false)

	const name = chatTitle(chat).trim() || "Muse"
	const status = liveStatus?.trim() || null
	const profileAria = museProfileLabel(name, status)
	const isMuted = chat.muteMode !== "off"
	const isPinned = Boolean(chat.pinnedAt)

	const applyChatAction = async (
		action: "pin" | "archive" | "mute",
		value: boolean | "off" | "8h" | "1w" | "forever",
	) => {
		try {
			const state =
				action === "pin"
					? await api.pinChat(chat.id, Boolean(value))
					: action === "archive"
						? await api.archiveChat(chat.id, Boolean(value))
						: await api.muteChat(chat.id, value as "off" | "8h" | "1w" | "forever")
			useChatStore.getState().patchChatState(state)
			setMenuOpen(false)
			setShowMute(false)
		} catch (error) {
			toast.error(error instanceof Error ? error.message : "Failed to update chat")
		}
	}

	const rightPill = (
		<div className="pointer-events-auto flex h-9 items-center gap-0.5 rounded-full border border-border bg-popover px-1 shadow-sm">
			<button
				type="button"
				aria-label="Search in conversation"
				title="Search in conversation"
				onClick={onOpenSearch}
				className="flex h-[30px] w-[30px] cursor-pointer items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
			>
				<Search className="h-[17px] w-[17px]" />
			</button>
			<Popover
				open={menuOpen}
				onOpenChange={(open) => {
					setMenuOpen(open)
					if (!open) setShowMute(false)
				}}
			>
				<PopoverTrigger asChild>
					<button
						type="button"
						aria-label="Menu"
						title="Menu"
						className="flex h-[30px] w-[30px] cursor-pointer items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
					>
						<MoreVertical className="h-[17px] w-[17px]" />
					</button>
				</PopoverTrigger>
				<PopoverContent side="bottom" align="end" className="w-56 p-1.5 rounded-xl">
					<div className="flex flex-col gap-0.5">
						<button
							type="button"
							onClick={() => {
								setMenuOpen(false)
								onOpenInfo()
							}}
							className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
						>
							<User className="h-4 w-4 text-muted-foreground" />
							<span>Muse info</span>
						</button>
						<button
							type="button"
							onClick={() => {
								setMenuOpen(false)
								onOpenSearch()
							}}
							className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
						>
							<Search className="h-4 w-4 text-muted-foreground" />
							<span>Search</span>
						</button>
						{isMuted ? (
							<button
								type="button"
								onClick={() => applyChatAction("mute", "off")}
								className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
							>
								<VolumeX className="h-4 w-4 text-muted-foreground" />
								<span>Unmute notifications</span>
							</button>
						) : (
							<>
								<button
									type="button"
									onClick={() => setShowMute((v) => !v)}
									className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
								>
									<VolumeX className="h-4 w-4 text-muted-foreground" />
									<span className="flex-1">Mute notifications</span>
									<ChevronRight className={cn("h-3.5 w-3.5 text-muted-foreground transition-transform", showMute && "rotate-90")} />
								</button>
								{showMute && (
									<div className="flex flex-col gap-0.5 pl-9 pb-1">
										{(
											[
												["8h", "8 hours"],
												["1w", "1 week"],
												["forever", "Always"],
											] as const
										).map(([mode, label]) => (
											<button
												key={mode}
												type="button"
												onClick={() => applyChatAction("mute", mode)}
												className="rounded-lg px-2 py-1.5 text-left text-xs font-medium hover:bg-muted"
											>
												{label}
											</button>
										))}
									</div>
								)}
							</>
						)}
						<button
							type="button"
							onClick={() => applyChatAction("pin", !isPinned)}
							className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
						>
							<Pin className="h-4 w-4 text-muted-foreground" />
							<span>{isPinned ? "Unpin chat" : "Pin chat"}</span>
						</button>
						<button
							type="button"
							onClick={() => applyChatAction("archive", !chat.archived)}
							className="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm hover:bg-muted"
						>
							<Archive className="h-4 w-4 text-muted-foreground" />
							<span>{chat.archived ? "Unarchive chat" : "Archive chat"}</span>
						</button>
					</div>
				</PopoverContent>
			</Popover>
		</div>
	)

	const backPill = onBack ? (
		<button
			type="button"
			aria-label="Back to chats"
			title="Back to chats"
			onClick={onBack}
			className="pointer-events-auto flex h-9 w-9 cursor-pointer items-center justify-center rounded-full border border-border bg-popover text-muted-foreground shadow-sm transition-colors hover:bg-muted hover:text-foreground md:hidden"
		>
			<ChevronLeft className="h-[18px] w-[18px]" />
		</button>
	) : null

	const isClipped = backdropMode === "clip"
	const backdrop = isClipped ? null : (
		<div
			aria-hidden="true"
			className="pointer-events-none absolute inset-0 flex flex-col"
		>
			<div
				style={{ height: layout.compact ? Math.round(layout.headerHeight * 0.72) : 124 }}
				className="w-full shrink-0 bg-background"
			/>
			<div className="w-full flex-1 bg-gradient-to-b from-background to-transparent" />
		</div>
	)

	const containerClass = isClipped
		? "relative w-full shrink-0 z-20"
		: "pointer-events-none absolute inset-x-0 top-0 z-20"

	if (layout.compact) {
		return (
			<div
				data-muse-header="compact"
				style={{ height: layout.headerHeight }}
				className={containerClass}
			>
				{backdrop}
				<div className="relative flex h-full items-center justify-between gap-2 px-3.5">
					<div className="flex shrink-0 items-center">{backPill}</div>
					<button
						type="button"
						aria-label={profileAria}
						title={profileAria}
						onClick={onOpenInfo}
						className="pointer-events-auto flex min-w-0 max-w-[340px] cursor-pointer items-center gap-2 rounded-full border border-border/60 bg-popover py-1 pl-1 pr-3 shadow-sm transition-colors hover:bg-accent/50"
					>
						<Avatar className="h-[38px] w-[38px] shrink-0 border border-border">
							{avatarUrl && <AvatarImage src={avatarUrl} alt={name} />}
							<AvatarFallback className="bg-primary/15 text-primary">
								<Sparkles className="h-4 w-4" />
							</AvatarFallback>
						</Avatar>
						<div className="flex min-w-0 flex-col items-start text-left">
							<span className="max-w-full truncate text-sm font-bold text-foreground">{name}</span>
							{status && (
								<span className="max-w-full truncate text-[11px] text-muted-foreground">{status}</span>
							)}
						</div>
					</button>
					<div className="flex shrink-0 items-center">{rightPill}</div>
				</div>
			</div>
		)
	}

	return (
		<div
			data-muse-header="full"
			style={{ height: layout.headerHeight }}
			className={containerClass}
		>
			{backdrop}
			{/* Centered 88 px photo + overlapping rounded name/status pill */}
			<div className="relative flex w-full justify-center px-24 pt-4">
				<button
					type="button"
					aria-label={profileAria}
					title={profileAria}
					onClick={onOpenInfo}
					className="pointer-events-auto flex max-w-full cursor-pointer flex-col items-center focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary rounded-2xl"
				>
					<Avatar className="h-[88px] w-[88px] shrink-0 border border-border shadow-sm">
						{avatarUrl && <AvatarImage src={avatarUrl} alt={name} />}
						<AvatarFallback className="bg-primary/15 text-primary">
							<Sparkles className="h-9 w-9" />
						</AvatarFallback>
					</Avatar>
					<div className="-mt-3.5 relative z-10 flex max-w-full flex-col items-center rounded-full border border-border/60 bg-popover px-4 py-1 shadow-sm">
						<span className="max-w-full truncate text-sm font-bold text-foreground">{name}</span>
						{status && (
							<span className="max-w-full truncate text-xs text-muted-foreground">{status}</span>
						)}
					</div>
				</button>
			</div>
			{/* Side pills row */}
			<div className="pointer-events-none absolute inset-x-3.5 top-3 flex items-center justify-between">
				<div className="flex shrink-0 items-center">{backPill}</div>
				<div className="flex shrink-0 items-center">{rightPill}</div>
			</div>
		</div>
	)
}
