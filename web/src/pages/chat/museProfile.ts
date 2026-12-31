import type { Chat } from "@/lib/api"

/** Full floating Muse header height (from WhatsApp Web). */
export const MUSE_HEADER_FULL_HEIGHT = 176
/** Compact floating Muse header height used in very short windows. */
export const MUSE_HEADER_COMPACT_HEIGHT = 64
/** Sticky date pill top offset beneath the full Muse header (142 + 12 px). */
export const MUSE_STICKY_DATE_FULL_TOP = 154
/** Sticky date pill top offset beneath the compact Muse header (64 + 12 px). */
export const MUSE_STICKY_DATE_COMPACT_TOP = 76
/** Message list top inset in compact Muse header mode. */
export const MUSE_LIST_INSET_COMPACT = 68
/** Viewport height below which the Muse header switches to compact mode. */
export const MUSE_COMPACT_HEIGHT_THRESHOLD = 420

export interface MuseHeaderLayout {
	floating: boolean
	compact: boolean
	headerHeight: number
	listTopInset: number
	stickyDateTop: number
}

/** Only Muse gets the floating profile header and dedicated info screen. */
export function isMuseChat(chat: Pick<Chat, "bot"> | null | undefined): boolean {
	return chat?.bot === "muse"
}

export type MuseHeaderBackdrop = "gradient" | "clip"

/** Extract alpha (0..1) from an rgb()/rgba()/color(... / alpha) CSS string. */
export function parseCssAlpha(color: string | null | undefined): number {
	if (!color) return 1
	const c = color.trim().toLowerCase()
	if (c === "transparent") return 0
	const slash = c.match(/\/\s*([0-9.]+)(%?)\s*\)/)
	if (slash) {
		const n = Number(slash[1])
		return slash[2] === "%" ? n / 100 : n
	}
	const rgba = c.match(/^rgba\([^,]+,[^,]+,[^,]+,\s*([0-9.]+)\s*\)$/)
	if (rgba) return Number(rgba[1])
	return 1
}

/**
 * Use a gradient fade when the chat background is opaque; otherwise clip the
 * message list strictly below the header so messages never bleed behind it.
 */
export function museHeaderBackdrop(bgAlpha: number): MuseHeaderBackdrop {
	return bgAlpha >= 0.99 ? "gradient" : "clip"
}

export function museHeaderLayout(
	useFloating: boolean,
	viewportHeight: number,
	backdrop: MuseHeaderBackdrop = "gradient",
): MuseHeaderLayout {
	if (!useFloating) {
		return {
			floating: false,
			compact: false,
			headerHeight: 0,
			listTopInset: 0,
			stickyDateTop: 0,
		}
	}
	const clip = backdrop === "clip"
	if (viewportHeight > 0 && viewportHeight < MUSE_COMPACT_HEIGHT_THRESHOLD) {
		return {
			floating: true,
			compact: true,
			headerHeight: MUSE_HEADER_COMPACT_HEIGHT,
			listTopInset: clip ? 0 : MUSE_LIST_INSET_COMPACT,
			stickyDateTop: clip ? 0 : MUSE_STICKY_DATE_COMPACT_TOP,
		}
	}
	return {
		floating: true,
		compact: false,
		headerHeight: MUSE_HEADER_FULL_HEIGHT,
		listTopInset: clip ? 0 : MUSE_HEADER_FULL_HEIGHT,
		stickyDateTop: clip ? 0 : MUSE_STICKY_DATE_FULL_TOP,
	}
}

export function museProfileLabel(name: string, status: string | null | undefined): string {
	const display = name.trim() || "Muse"
	const st = status?.trim() ?? ""
	return st ? `${display}, profile, ${st}` : `${display}, profile`
}

export type MuseInfoSection = "identity" | "library" | "actions"
export type MuseInfoAction = "search" | "starred" | "mute" | "pin" | "archive"

export const MUSE_INFO_SECTIONS: readonly MuseInfoSection[] = ["identity", "library", "actions"]
export const MUSE_INFO_ACTIONS: readonly MuseInfoAction[] = ["search", "starred", "mute", "pin", "archive"]

export function infoRowIds(chat: Pick<Chat, "bot" | "isGroup" | "isAnnouncement">): string[] {
	if (isMuseChat(chat)) {
		return ["muse_custom_identity", "muse_animate_avatar", "library", "search", "starred", "mute", "pin", "archive"]
	}
	if (chat.bot) {
		return ["search", "media_links_docs", "starred", "mute", "encryption"]
	}
	const rows = [
		"voice_call",
		"video_call",
		"search",
		"media_links_docs",
		"starred",
		"mute",
		"disappearing",
		"encryption",
	]
	if (chat.isGroup) {
		rows.push("members")
		if (!chat.isAnnouncement) rows.push("exit_group")
	}
	return rows
}
