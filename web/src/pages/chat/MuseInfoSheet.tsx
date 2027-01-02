import { useCallback, useEffect, useRef, useState } from "react"
import {
	Archive,
	ArrowLeft,
	ChevronRight,
	File,
	FileText,
	Image as ImageIcon,
	Link as LinkIcon,
	Loader2,
	Pin,
	Search,
	Sparkles,
	Star,
	Video,
	VolumeX,
} from "lucide-react"
import { toast } from "sonner"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { BoxedList } from "@/components/ui/boxed-list"
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, type Chat, type Message } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useChatStore } from "@/stores/chatStore"
import { botStatusOf, useTypingStore } from "@/stores/typingStore"
import { chatTitle } from "./communityList"
import { MUSE_INFO_ACTIONS, MUSE_INFO_SECTIONS } from "./museProfile"

const MUSE_LIBRARY_STRIP = 4
const INFO_PAGE = 30

interface MuseInfoSheetProps {
	open: boolean
	onOpenChange: (open: boolean) => void
	chat: Chat
	getAvatarUrl: (target: Chat) => string | undefined
	getMediaUrl: (url: string | undefined) => string | undefined
	formatDate: (timestamp: number) => string
	onSelectImage: (url: string | null) => void
	onOpenSearch?: () => void
	onOpenStarred?: () => void
}

/**
 * Dedicated Muse info screen built from modular sections (`MUSE_INFO_SECTIONS`
 * and `MUSE_INFO_ACTIONS`) so future groups can be appended without rewriting
 * the layout.
 */
export function MuseInfoSheet({
	open,
	onOpenChange,
	chat,
	getAvatarUrl,
	getMediaUrl,
	formatDate,
	onSelectImage,
	onOpenSearch,
	onOpenStarred,
}: MuseInfoSheetProps) {
	const botStatus = useTypingStore((s) => s.botStatus)
	useTypingStore((s) => s.tick)
	const liveStatus = botStatusOf(botStatus, chat.id)

	const [libraryOpen, setLibraryOpen] = useState(false)
	const [museCustomIdentity, setMuseCustomIdentity] = useState(false)
	const [museAnimateAvatar, setMuseAnimateAvatar] = useState(false)
	const [savingIdentity, setSavingIdentity] = useState(false)
	const [loadingIdentity, setLoadingIdentity] = useState(false)

	const [media, setMedia] = useState<Message[]>([])
	const [docs, setDocs] = useState<Message[]>([])
	const [links, setLinks] = useState<Message[]>([])
	const [hasMoreMedia, setHasMoreMedia] = useState(true)
	const [hasMoreDocs, setHasMoreDocs] = useState(true)
	const [hasMoreLinks, setHasMoreLinks] = useState(true)
	const [loadingMedia, setLoadingMedia] = useState(false)
	const [loadingDocs, setLoadingDocs] = useState(false)
	const [loadingLinks, setLoadingLinks] = useState(false)

	const loadingMediaRef = useRef(false)
	const loadingDocsRef = useRef(false)
	const loadingLinksRef = useRef(false)

	const fetchMedia = useCallback(
		async (before?: number) => {
			if (!chat.id || loadingMediaRef.current) return
			loadingMediaRef.current = true
			setLoadingMedia(true)
			try {
				const data = await api.getChatMedia(chat.id, INFO_PAGE, before)
				if (data && data.length > 0) {
					setMedia((prev) => (before ? [...prev, ...data] : data))
					setHasMoreMedia(data.length === INFO_PAGE)
				} else {
					setHasMoreMedia(false)
				}
			} catch (error) {
				console.error("Failed to fetch media:", error)
			} finally {
				loadingMediaRef.current = false
				setLoadingMedia(false)
			}
		},
		[chat.id],
	)

	const fetchDocs = useCallback(
		async (before?: number) => {
			if (!chat.id || loadingDocsRef.current) return
			loadingDocsRef.current = true
			setLoadingDocs(true)
			try {
				const data = await api.getChatDocs(chat.id, INFO_PAGE, before)
				if (data && data.length > 0) {
					setDocs((prev) => (before ? [...prev, ...data] : data))
					setHasMoreDocs(data.length === INFO_PAGE)
				} else {
					setHasMoreDocs(false)
				}
			} catch (error) {
				console.error("Failed to fetch docs:", error)
			} finally {
				loadingDocsRef.current = false
				setLoadingDocs(false)
			}
		},
		[chat.id],
	)

	const fetchLinks = useCallback(
		async (before?: number) => {
			if (!chat.id || loadingLinksRef.current) return
			loadingLinksRef.current = true
			setLoadingLinks(true)
			try {
				const data = await api.getChatLinks(chat.id, INFO_PAGE, before)
				if (data && data.length > 0) {
					setLinks((prev) => (before ? [...prev, ...data] : data))
					setHasMoreLinks(data.length === INFO_PAGE)
				} else {
					setHasMoreLinks(false)
				}
			} catch (error) {
				console.error("Failed to fetch links:", error)
			} finally {
				loadingLinksRef.current = false
				setLoadingLinks(false)
			}
		},
		[chat.id],
	)

	useEffect(() => {
		if (!open) return
		setLibraryOpen(false)
		setMedia([])
		setDocs([])
		setLinks([])
		setHasMoreMedia(true)
		setHasMoreDocs(true)
		setHasMoreLinks(true)
		fetchMedia()
		fetchDocs()
		fetchLinks()

		let cancelled = false
		setLoadingIdentity(true)
		api
			.getSettings()
			.then((settings) => {
				if (!cancelled) {
					setMuseCustomIdentity(settings.muse_custom_identity === "true")
					setMuseAnimateAvatar(settings.muse_animate_avatar === "true")
				}
			})
			.catch(() => {})
			.finally(() => {
				if (!cancelled) setLoadingIdentity(false)
			})
		return () => {
			cancelled = true
		}
		// eslint-disable-next-line react-hooks/exhaustive-deps
	}, [open, chat.id])

	const toggleMuseCustomIdentity = async (enabled: boolean) => {
		if (savingIdentity) return
		const previous = museCustomIdentity
		setMuseCustomIdentity(enabled)
		setSavingIdentity(true)
		try {
			const res = await api.updateSettings({ muse_custom_identity: enabled ? "true" : "false" })
			setMuseCustomIdentity((res.muse_custom_identity ?? (enabled ? "true" : "false")) === "true")
		} catch (err) {
			setMuseCustomIdentity(previous)
			toast.error(err instanceof Error ? err.message : "Failed to save setting")
		} finally {
			setSavingIdentity(false)
		}
	}

	const toggleMuseAnimateAvatar = async (enabled: boolean) => {
		if (savingIdentity) return
		const previous = museAnimateAvatar
		setMuseAnimateAvatar(enabled)
		setSavingIdentity(true)
		try {
			const res = await api.updateSettings({ muse_animate_avatar: enabled ? "true" : "false" })
			setMuseAnimateAvatar((res.muse_animate_avatar ?? (enabled ? "true" : "false")) === "true")
		} catch (err) {
			setMuseAnimateAvatar(previous)
			toast.error(err instanceof Error ? err.message : "Failed to save setting")
		} finally {
			setSavingIdentity(false)
		}
	}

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
		} catch (error) {
			toast.error(error instanceof Error ? error.message : "Failed to update chat")
		}
	}

	const name = chatTitle(chat).trim() || "Muse"
	const avatarUrl = chat.avatar?.trim() ? getAvatarUrl(chat) : undefined
	const total = media.length + docs.length + links.length
	const hasMoreAny = media.length >= INFO_PAGE || docs.length >= INFO_PAGE || links.length >= INFO_PAGE
	const countLabel = loadingMedia && total === 0 ? "" : hasMoreAny ? `${total}+` : String(total)
	const muted = chat.muteMode !== "off"
	const isPinned = Boolean(chat.pinnedAt)

	const handleScroll = (
		e: React.UIEvent<HTMLDivElement>,
		items: Message[],
		hasMore: boolean,
		loadingRef: React.MutableRefObject<boolean>,
		fetchFn: (before?: number) => Promise<void>,
	) => {
		const target = e.currentTarget
		if (
			target.scrollHeight - target.scrollTop - target.clientHeight < 50 &&
			!loadingRef.current &&
			hasMore &&
			items.length > 0
		) {
			const oldest = items[items.length - 1]
			if (oldest) fetchFn(oldest.timestamp)
		}
	}

	return (
		<Sheet open={open} onOpenChange={onOpenChange}>
			<SheetContent
				side="right"
				className="w-full sm:max-w-md p-0 flex flex-col h-full bg-background border-l border-border/40 overflow-hidden"
			>
				<SheetHeader className="p-4 border-b border-border/40 bg-muted/20 shrink-0">
					<SheetTitle className="text-lg font-bold flex items-center gap-2">
						{libraryOpen && (
							<button
								type="button"
								aria-label="Back"
								onClick={() => setLibraryOpen(false)}
								className="rounded-button p-1 hover:bg-muted text-muted-foreground hover:text-foreground"
							>
								<ArrowLeft className="h-4 w-4" />
							</button>
						)}
						<span>{libraryOpen ? "Library" : "Muse info"}</span>
					</SheetTitle>
				</SheetHeader>

				{!libraryOpen ? (
					<div className="flex-1 overflow-y-auto p-4 flex flex-col gap-3">
						{/* Profile header */}
						<div className="flex flex-col items-center gap-2 py-2">
							<button
								type="button"
								disabled={!avatarUrl}
								aria-label={avatarUrl ? "View photo" : name}
								onClick={() => {
									if (avatarUrl) onSelectImage(avatarUrl)
								}}
								className={cn(
									"rounded-full border border-border overflow-hidden focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary",
									avatarUrl ? "cursor-pointer" : "cursor-default",
								)}
							>
								<Avatar className="h-28 w-28">
									{avatarUrl && <AvatarImage src={avatarUrl} alt={name} />}
									<AvatarFallback className="bg-primary/15 text-primary">
										<Sparkles className="h-12 w-12" />
									</AvatarFallback>
								</Avatar>
							</button>
							<h2 className="text-xl font-bold text-center break-words max-w-full">{name}</h2>
							{liveStatus && (
								<p className="text-sm text-muted-foreground text-center break-words max-w-full">
									{liveStatus}
								</p>
							)}
						</div>

						{MUSE_INFO_SECTIONS.map((section) => (
							<div key={section} className="flex flex-col gap-3 border-t border-border/30 pt-3">
								{section === "identity" && (
									<>
									<div className="flex items-center justify-between gap-3 px-2 py-1">
										<div className="min-w-0 flex-1">
											<p className="text-sm font-medium text-foreground">
												Show Muse&apos;s custom name and photo
											</p>
											<p className="text-xs text-muted-foreground">
												When off, show the name Muse and the default photo.
											</p>
										</div>
										<Switch
											checked={museCustomIdentity}
											disabled={loadingIdentity || savingIdentity}
											onCheckedChange={toggleMuseCustomIdentity}
											aria-label="Show Muse's custom name and photo"
										/>
									</div>
									<div className={`flex items-center justify-between gap-3 px-2 py-2 ${!museCustomIdentity ? "opacity-65" : ""}`}>
										<div className="min-w-0 flex-1 space-y-0.5">
											<p className="text-sm font-medium">Animate Muse's avatar</p>
											<p className="text-xs text-muted-foreground">
												Uses Muse's animated avatar when custom name and photo is enabled.
											</p>
										</div>
										<Switch
											checked={museAnimateAvatar}
											disabled={loadingIdentity || savingIdentity}
											onCheckedChange={toggleMuseAnimateAvatar}
											aria-label="Animate Muse's avatar"
										/>
									</div>
									</>
								)}

								{section === "library" && (
									<div className="flex flex-col gap-2">
										<button
											type="button"
											onClick={() => setLibraryOpen(true)}
											className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left hover:bg-muted/45 transition-colors"
										>
											<ImageIcon className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
											<span className="flex-1 text-sm text-foreground">Library</span>
											<span className="text-xs text-muted-foreground">{countLabel}</span>
											<ChevronRight className="h-4 w-4 text-muted-foreground shrink-0" />
										</button>
										{media.length > 0 && (
											<div className="flex gap-2 px-2">
												{media.slice(0, MUSE_LIBRARY_STRIP).map((m) => {
													const url = getMediaUrl(m.mediaUrl)
													return (
														<div
															key={m.id}
															className="h-[62px] w-[62px] shrink-0 overflow-hidden rounded-lg border border-border/40 bg-muted/20 cursor-pointer"
														>
															{m.type === "image" && url ? (
																<img
																	src={url}
																	alt=""
																	className="h-full w-full object-cover"
																	onClick={() => onSelectImage(url)}
																/>
															) : (
																<div
																	className="flex h-full w-full items-center justify-center"
																	onClick={() => {
																		if (url) window.open(url, "_blank")
																	}}
																>
																	<Video className="h-5 w-5 text-muted-foreground" />
																</div>
															)}
														</div>
													)
												})}
											</div>
										)}
									</div>
								)}

								{section === "actions" && (
									<div className="flex flex-col gap-0.5">
										{MUSE_INFO_ACTIONS.map((action) => {
											if (action === "search") {
												return (
													<button
														key={action}
														type="button"
														onClick={() => {
															onOpenChange(false)
															onOpenSearch?.()
														}}
														className="flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left text-sm hover:bg-muted/45 transition-colors"
													>
														<Search className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
														<span>Search</span>
													</button>
												)
											}
											if (action === "starred") {
												return (
													<button
														key={action}
														type="button"
														onClick={() => {
															onOpenChange(false)
															onOpenStarred?.()
														}}
														className="flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left text-sm hover:bg-muted/45 transition-colors"
													>
														<Star className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
														<span>Starred messages</span>
													</button>
												)
											}
											if (action === "mute") {
												return (
													<div key={action} className="flex flex-col gap-2 px-2 py-2">
														<div className="flex items-center gap-3">
															<VolumeX className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
															<div>
																<p className="text-sm text-foreground">Notifications</p>
																<p className="text-xs text-muted-foreground">{muted ? "Muted" : "On"}</p>
															</div>
														</div>
														<div className="grid grid-cols-4 gap-1 rounded-xl border border-border/30 bg-muted/50 p-1">
															{(
																[
																	["off", "On"],
																	["8h", "8 hours"],
																	["1w", "1 week"],
																	["forever", "Always off"],
																] as const
															).map(([mode, label]) => {
																const selected =
																	mode === "off"
																		? !muted
																		: mode === "forever"
																			? muted && chat.muteMode !== "until"
																			: false
																return (
																	<button
																		key={mode}
																		type="button"
																		onClick={() => applyChatAction("mute", mode)}
																		className={cn(
																			"rounded-lg px-2 py-1.5 text-xs transition-colors",
																			selected
																				? "bg-primary/18 font-bold text-primary"
																				: "text-muted-foreground hover:text-foreground",
																		)}
																	>
																		{label}
																	</button>
																)
															})}
														</div>
													</div>
												)
											}
											if (action === "pin") {
												return (
													<button
														key={action}
														type="button"
														onClick={() => applyChatAction("pin", !isPinned)}
														className="flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left text-sm hover:bg-muted/45 transition-colors"
													>
														<Pin className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
														<span>{isPinned ? "Unpin chat" : "Pin chat"}</span>
													</button>
												)
											}
											return (
												<button
													key={action}
													type="button"
													onClick={() => applyChatAction("archive", !chat.archived)}
													className="flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left text-sm hover:bg-muted/45 transition-colors"
												>
													<Archive className="h-4.5 w-4.5 text-muted-foreground shrink-0" />
													<span>{chat.archived ? "Unarchive chat" : "Archive chat"}</span>
												</button>
											)
										})}
									</div>
								)}
							</div>
						))}
					</div>
				) : (
					<div className="flex-1 flex flex-col min-h-0 overflow-hidden">
						<Tabs defaultValue="media" className="flex-1 flex flex-col h-full">
							<div className="px-4 pt-4 shrink-0">
								<TabsList className="grid w-full grid-cols-3 bg-muted/50 p-1">
									<TabsTrigger value="media" className="text-xs">
										Media
									</TabsTrigger>
									<TabsTrigger value="docs" className="text-xs">
										Docs
									</TabsTrigger>
									<TabsTrigger value="links" className="text-xs">
										Links
									</TabsTrigger>
								</TabsList>
							</div>

							<TabsContent value="media" className="flex-1 min-h-0 mt-0 outline-none overflow-hidden">
								<div
									className="h-full overflow-y-auto p-4"
									onScroll={(e) => handleScroll(e, media, hasMoreMedia, loadingMediaRef, fetchMedia)}
								>
									{media.length > 0 ? (
										<div className="grid grid-cols-3 gap-2">
											{media.map((m) => (
												<div
													key={m.id}
													className="aspect-square rounded-lg overflow-hidden border border-border/40 bg-muted/20 group relative"
												>
													{m.type === "image" ? (
														<img
															src={getMediaUrl(m.mediaUrl)}
															alt=""
															className="w-full h-full object-cover cursor-pointer hover:scale-110 transition-transform duration-500"
															onClick={() => onSelectImage(getMediaUrl(m.mediaUrl) || null)}
														/>
													) : (
														<div
															className="w-full h-full flex items-center justify-center cursor-pointer"
															onClick={() => window.open(getMediaUrl(m.mediaUrl), "_blank")}
														>
															<Video className="h-8 w-8 text-primary/40" />
														</div>
													)}
												</div>
											))}
										</div>
									) : loadingMedia ? (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground">
											<Loader2 className="h-8 w-8 animate-spin text-primary mb-2" />
											<p className="text-sm">Loading media...</p>
										</div>
									) : (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground opacity-40">
											<ImageIcon className="h-12 w-12 mb-2" />
											<p className="text-sm">No media shared yet</p>
										</div>
									)}
								</div>
							</TabsContent>

							<TabsContent value="docs" className="flex-1 min-h-0 mt-0 outline-none overflow-hidden">
								<div
									className="h-full overflow-y-auto p-4"
									onScroll={(e) => handleScroll(e, docs, hasMoreDocs, loadingDocsRef, fetchDocs)}
								>
									{docs.length > 0 ? (
										<BoxedList className="space-y-3">
											{docs.map((m) => (
												<a
													key={m.id}
													href={getMediaUrl(m.mediaUrl)}
													target="_blank"
													rel="noopener noreferrer"
													className="flex items-center gap-3 p-3 rounded-xl border border-border/40 hover:bg-muted/50 transition-colors"
												>
													<div className="w-10 h-10 bg-blue-500/10 rounded-lg flex items-center justify-center text-blue-600">
														<File className="h-5 w-5" />
													</div>
													<div className="flex-1 min-w-0">
														<p className="text-sm font-bold truncate">Document</p>
														<p className="text-[10px] text-muted-foreground">{formatDate(m.timestamp)}</p>
													</div>
												</a>
											))}
										</BoxedList>
									) : loadingDocs ? (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground">
											<Loader2 className="h-8 w-8 animate-spin text-primary mb-2" />
											<p className="text-sm">Loading documents...</p>
										</div>
									) : (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground opacity-40">
											<FileText className="h-12 w-12 mb-2" />
											<p className="text-sm">No documents shared yet</p>
										</div>
									)}
								</div>
							</TabsContent>

							<TabsContent value="links" className="flex-1 min-h-0 mt-0 outline-none overflow-hidden">
								<div
									className="h-full overflow-y-auto p-4"
									onScroll={(e) => handleScroll(e, links, hasMoreLinks, loadingLinksRef, fetchLinks)}
								>
									{links.length > 0 ? (
										<BoxedList className="space-y-3">
											{links.map((m) =>
												m.content
													.match(/(https?:\/\/[^\s]+)/g)
													?.map((url, i) => (
														<a
															key={`${m.id}-${i}`}
															href={url}
															target="_blank"
															rel="noopener noreferrer"
															className="flex items-center gap-3 p-3 rounded-xl border border-border/40 hover:bg-muted/50 transition-colors"
														>
															<div className="w-10 h-10 bg-green-500/10 rounded-lg flex items-center justify-center text-green-600">
																<LinkIcon className="h-5 w-5" />
															</div>
															<div className="flex-1 min-w-0">
																<p className="text-sm font-medium text-blue-500 truncate">{url}</p>
																<p className="text-[10px] text-muted-foreground">
																	{formatDate(m.timestamp)}
																</p>
															</div>
														</a>
													)),
											)}
										</BoxedList>
									) : loadingLinks ? (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground">
											<Loader2 className="h-8 w-8 animate-spin text-primary mb-2" />
											<p className="text-sm">Loading links...</p>
										</div>
									) : (
										<div className="flex flex-col items-center justify-center h-full py-12 text-muted-foreground opacity-40">
											<LinkIcon className="h-12 w-12 mb-2" />
											<p className="text-sm">No links shared yet</p>
										</div>
									)}
								</div>
							</TabsContent>
						</Tabs>
					</div>
				)}
			</SheetContent>
		</Sheet>
	)
}
