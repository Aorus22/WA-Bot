import { useEffect, useState, useRef } from "react"
import { X, Download, ExternalLink, Star, ChevronLeft, ChevronRight } from "lucide-react"
import { TransformWrapper, TransformComponent } from "react-zoom-pan-pinch"

export interface AlbumViewerItem {
	url: string
	mediaType: "image" | "video"
	caption?: string
}

interface ChatImageViewerModalProps {
	open: boolean
	onOpenChange: (open: boolean) => void
	imageUrl: string | null
	sourceRect: DOMRect | null
	onClose: () => void
	onFavorite?: (url: string) => void
	albumItems?: AlbumViewerItem[] | null
	initialIndex?: number
}

export function ChatImageViewerModal({ open, onOpenChange: _onOpenChange, imageUrl, sourceRect: _sourceRect, onClose, onFavorite, albumItems, initialIndex = 0 }: ChatImageViewerModalProps) {
	const [ready, setReady] = useState(false)
	const [closing, setClosing] = useState(false)
	const [activeIndex, setActiveIndex] = useState(initialIndex)
	const containerRef = useRef<HTMLDivElement>(null)

	useEffect(() => {
		setActiveIndex(initialIndex)
	}, [initialIndex, open])

	const hasAlbum = !!(albumItems && albumItems.length > 0)
	const currentItem = hasAlbum ? albumItems![Math.min(activeIndex, albumItems!.length - 1)] : null
	const activeUrl = currentItem ? currentItem.url : imageUrl
	const isVideo = currentItem?.mediaType === "video"

	useEffect(() => {
		if (!open || !hasAlbum) return
		const onKey = (e: KeyboardEvent) => {
			if (e.key === "ArrowLeft") {
				setActiveIndex((i) => (i > 0 ? i - 1 : albumItems!.length - 1))
			} else if (e.key === "ArrowRight") {
				setActiveIndex((i) => (i + 1) % albumItems!.length)
			}
		}
		window.addEventListener("keydown", onKey)
		return () => window.removeEventListener("keydown", onKey)
	}, [open, hasAlbum, albumItems])

	useEffect(() => {
		if (open) {
			document.body.style.overflow = "hidden"
			requestAnimationFrame(() => requestAnimationFrame(() => setReady(true)))
		} else {
			document.body.style.overflow = ""
			setReady(false)
			setClosing(false)
		}
		return () => { document.body.style.overflow = "" }
	}, [open])

	const handleClose = () => {
		setClosing(true)
		setTimeout(() => onClose(), 250)
	}

	if (!open || !activeUrl) return null

	return (
		<div
			ref={containerRef}
			className="fixed inset-0 z-50"
			style={{ opacity: closing ? 0 : 1, transition: "opacity 250ms" }}
		>
			<div
				className="absolute inset-0"
				style={{
					backgroundColor: "var(--viewer-scrim)",
					opacity: ready ? 1 : 0,
					transition: "opacity 300ms",
				}}
				onClick={handleClose}
			/>

			<div
				className="fixed inset-0 z-10 flex items-center justify-center"
				style={{
					opacity: closing ? 0 : 1,
					transition: "opacity 250ms",
				}}
			>
				{isVideo ? (
					<video
						key={activeUrl}
						src={activeUrl}
						controls
						autoPlay
						style={{
							maxWidth: "90vw",
							maxHeight: "85vh",
							borderRadius: "var(--shape-viewer-image)",
							boxShadow: "var(--viewer-image-shadow)",
						}}
					/>
				) : (
					<TransformWrapper
						key={activeUrl}
						initialScale={1}
						minScale={0.5}
						maxScale={5}
						centerOnInit
						doubleClick={{ mode: "toggle" }}
						wheel={{ step: 0.2 }}
						panning={{ velocityDisabled: true }}
					>
						<TransformComponent
							wrapperStyle={{ width: "100vw", height: "100vh" }}
							contentStyle={{ display: "flex", alignItems: "center", justifyContent: "center", width: "100vw", height: "100vh" }}
						>
							<img
								src={activeUrl}
								alt={currentItem?.caption || "Full size"}
								style={{
									maxWidth: "95vw",
									maxHeight: "90vh",
									borderRadius: "var(--shape-viewer-image)",
									objectFit: "contain",
									boxShadow: "var(--viewer-image-shadow)",
								}}
								draggable={false}
							/>
						</TransformComponent>
					</TransformWrapper>
				)}
				{hasAlbum && albumItems!.length > 1 && (
					<>
						<button
							type="button"
							onClick={(e) => {
								e.stopPropagation()
								setActiveIndex((i) => (i > 0 ? i - 1 : albumItems!.length - 1))
							}}
							className="fixed left-4 top-1/2 -translate-y-1/2 z-30 p-2.5 rounded-full bg-black/50 text-white hover:bg-black/75 transition-colors"
							title="Previous"
						>
							<ChevronLeft className="h-6 w-6" />
						</button>
						<button
							type="button"
							onClick={(e) => {
								e.stopPropagation()
								setActiveIndex((i) => (i + 1) % albumItems!.length)
							}}
							className="fixed right-4 top-1/2 -translate-y-1/2 z-30 p-2.5 rounded-full bg-black/50 text-white hover:bg-black/75 transition-colors"
							title="Next"
						>
							<ChevronRight className="h-6 w-6" />
						</button>
						<div className="fixed bottom-4 left-1/2 -translate-x-1/2 z-30 px-3 py-1 rounded-full bg-black/60 text-white text-xs font-medium">
							{activeIndex + 1} / {albumItems!.length}{currentItem?.caption ? ` · ${currentItem.caption}` : ""}
						</div>
					</>
				)}
			</div>

			{/* Actions bar */}
			<div
				className="fixed top-3 right-3 z-20 flex items-center gap-1.5"
				style={{
					opacity: ready && !closing ? 1 : 0,
					transition: "opacity 200ms",
				}}
			>
				{onFavorite && !isVideo && (
					<button
						data-adw-round-control=""
						data-image-viewer-osd=""
						onClick={() => onFavorite(activeUrl)}
						className="p-2 backdrop-blur-md transition-colors"
						title="Add to favorites"
					>
						<Star className="h-4 w-4" />
					</button>
				)}
				<button
					data-adw-round-control=""
					data-image-viewer-osd=""
					onClick={() => window.open(activeUrl, '_blank')}
					className="p-2 backdrop-blur-md transition-colors"
				>
					<ExternalLink className="h-4 w-4" />
				</button>
				<a
					data-adw-round-control=""
					data-adw-icon-button=""
					data-image-viewer-osd=""
					href={activeUrl}
					download
					className="p-2 backdrop-blur-md transition-colors"
					onClick={(e) => e.stopPropagation()}
				>
					<Download className="h-4 w-4" />
				</a>
				<button
					data-adw-round-control=""
					data-image-viewer-osd=""
					onClick={handleClose}
					className="p-2 backdrop-blur-md transition-colors"
				>
					<X className="h-5 w-5" />
				</button>
			</div>
		</div>
	)
}
