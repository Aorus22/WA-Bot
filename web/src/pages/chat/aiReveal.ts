import type { AIBlock } from "@/lib/api"

/** Delay between revealed words while an AI response is streaming. */
export const REVEAL_STEP_MS = 50

export interface StreamRevealState {
	shownChars: number
	lastFullChars: number
	lastDeltaChars: number
	finished: boolean
}

/** Counts total revealable characters across ordered AI blocks. */
export function totalRevealChars(blocks: AIBlock[]): number {
	let total = 0
	for (const b of blocks) {
		if (b.type === "markdown") total += Array.from(b.text || "").length
		else if (b.type === "code") total += Array.from(b.code || "").length
		else if (b.type === "latex") total += Array.from(b.latex || "").length
	}
	return total
}

/**
 * Updates reveal state when a message renders or receives a new edit.
 * Guarantees:
 * - finished, non-streaming, or reduced-motion messages show immediately;
 * - shownChars never decreases (never replays text already shown);
 * - lag never grows much beyond roughly one edit chunk.
 */
export function updateStreamReveal(
	prev: StreamRevealState | null,
	fullChars: number,
	activelyStreaming: boolean,
	reduceMotion: boolean,
): StreamRevealState {
	if (!activelyStreaming || reduceMotion) {
		return { shownChars: fullChars, lastFullChars: fullChars, lastDeltaChars: 0, finished: true }
	}
	if (!prev) {
		return { shownChars: 0, lastFullChars: fullChars, lastDeltaChars: fullChars, finished: false }
	}
	if (prev.finished) {
		return { shownChars: fullChars, lastFullChars: fullChars, lastDeltaChars: 0, finished: true }
	}
	if (fullChars < prev.shownChars) {
		return { shownChars: fullChars, lastFullChars: fullChars, lastDeltaChars: 0, finished: false }
	}
	let lastDelta = prev.lastDeltaChars
	let shown = prev.shownChars
	if (fullChars > prev.lastFullChars) {
		const delta = fullChars - prev.lastFullChars
		const maxLag = lastDelta > 0 ? lastDelta : delta
		const minShown = Math.max(0, fullChars - maxLag)
		shown = Math.min(fullChars, Math.max(shown, minShown))
		lastDelta = delta
	}
	return { shownChars: shown, lastFullChars: fullChars, lastDeltaChars: lastDelta, finished: false }
}

/** Advances shownChars by one word boundary across concatenated reveal text. */
export function stepRevealWord(blocks: AIBlock[], shownChars: number): number {
	let combined = ""
	for (const b of blocks) {
		if (b.type === "markdown") combined += b.text || ""
		else if (b.type === "code") combined += b.code || ""
		else if (b.type === "latex") combined += b.latex || ""
	}
	const chars = Array.from(combined)
	if (shownChars >= chars.length) return chars.length
	let i = shownChars
	while (i < chars.length && /\s/.test(chars[i])) i++
	while (i < chars.length && !/\s/.test(chars[i])) i++
	return i
}

function prefixChars(s: string, count: number): string {
	if (count <= 0) return ""
	const chars = Array.from(s)
	return count >= chars.length ? s : chars.slice(0, count).join("")
}

/**
 * Keeps partial streaming markdown valid by closing unclosed fenced code blocks
 * and trailing odd inline backticks or `**` emphasis markers.
 */
export function closeUnclosedMarkdown(partial: string): string {
	let out = partial
	let openFence: string | null = null
	for (const line of partial.split("\n")) {
		const trimmed = line.trimStart()
		if (openFence) {
			if (trimmed.startsWith(openFence)) openFence = null
		} else if (trimmed.startsWith("```")) {
			openFence = "```"
		} else if (trimmed.startsWith("~~~")) {
			openFence = "~~~"
		}
	}
	if (openFence) {
		if (!out.endsWith("\n")) out += "\n"
		return out + openFence
	}
	const lines = partial.split("\n")
	const lastLine = lines[lines.length - 1] ?? ""
	let tickCount = 0
	for (const ch of lastLine) if (ch === "`") tickCount++
	if (tickCount % 2 === 1) {
		return out + "`"
	}
	let inCode = false
	let boldCount = 0
	for (let i = 0; i < lastLine.length; i++) {
		if (lastLine[i] === "`") {
			inCode = !inCode
		} else if (!inCode && lastLine[i] === "*" && lastLine[i + 1] === "*") {
			boldCount++
			i++
		}
	}
	if (boldCount % 2 === 1) {
		return out + "**"
	}
	return out
}

/**
 * Slices ordered AI blocks to at most `budgetChars` of revealable text while
 * keeping active status rows visible.
 */
export function sliceAIBlocks(blocks: AIBlock[], budgetChars: number): AIBlock[] {
	let rem = budgetChars
	const out: AIBlock[] = []
	for (const block of blocks) {
		if (block.type === "markdown") {
			if (rem === 0) continue
			const text = block.text || ""
			const len = Array.from(text).length
			if (rem >= len) {
				rem -= len
				out.push(block)
			} else {
				out.push({ ...block, text: closeUnclosedMarkdown(prefixChars(text, rem)) })
				rem = 0
			}
		} else if (block.type === "code") {
			if (rem === 0) continue
			const code = block.code || ""
			const len = Array.from(code).length
			if (rem >= len) {
				rem -= len
				out.push(block)
			} else {
				out.push({ ...block, code: prefixChars(code, rem) })
				rem = 0
			}
		} else if (block.type === "latex") {
			if (rem === 0) continue
			const latex = block.latex || ""
			const len = Array.from(latex).length
			if (rem >= len) {
				rem -= len
				out.push(block)
			} else {
				out.push({ ...block, latex: prefixChars(latex, rem) })
				rem = 0
			}
		} else if (block.type === "status") {
			out.push(block)
		} else if (rem > 0) {
			out.push(block)
		}
	}
	return out
}
