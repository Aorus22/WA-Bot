import type { Chat } from "@/lib/api"

export type ChatListEntry =
	| { type: "chat"; chat: Chat }
	| { type: "community"; jid: string; name: string; chats: Chat[]; unread: number }

/**
 * Turns the sorted chat list into rows: the groups of a community become one
 * entry, at the place of the group with the newest message. Announcements come
 * first in it. Pinned chats stay where they are, in the pinned section.
 */
export function groupByCommunity(chats: Chat[]): ChatListEntry[] {
	const entries: ChatListEntry[] = []
	const communities = new Map<string, Extract<ChatListEntry, { type: "community" }>>()
	for (const chat of chats) {
		if (!chat.communityJid || chat.pinnedAt) {
			entries.push({ type: "chat", chat })
			continue
		}
		let community = communities.get(chat.communityJid)
		if (!community) {
			community = { type: "community", jid: chat.communityJid, name: chat.communityName || "Community", chats: [], unread: 0 }
			communities.set(chat.communityJid, community)
			entries.push(community)
		}
		if (chat.isAnnouncement) community.chats.unshift(chat)
		else community.chats.push(chat)
		community.unread += Number(chat.unread) || 0
	}
	return entries
}

/** The announcement group carries the name of its community. */
export const chatTitle = (chat: Chat) => (chat.isAnnouncement ? "Announcements" : chat.name)

const KEY = "wa-bot-collapsed-communities"

export function loadCollapsed(): Set<string> {
	try {
		return new Set(JSON.parse(localStorage.getItem(KEY) || "[]"))
	} catch {
		return new Set()
	}
}

export function saveCollapsed(collapsed: Set<string>) {
	localStorage.setItem(KEY, JSON.stringify([...collapsed]))
}
