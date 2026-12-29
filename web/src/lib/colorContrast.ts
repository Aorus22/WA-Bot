interface Rgb {
	r: number
	g: number
	b: number
}

function parseHex(hex: string): Rgb {
	const clean = hex.trim().replace(/^#/, "")
	const full = clean.length === 3
		? `${clean[0]}${clean[0]}${clean[1]}${clean[1]}${clean[2]}${clean[2]}`
		: clean.slice(0, 6)
	const n = Number.parseInt(full, 16)
	if (Number.isNaN(n)) return { r: 0, g: 0, b: 0 }
	return { r: ((n >> 16) & 255) / 255, g: ((n >> 8) & 255) / 255, b: (n & 255) / 255 }
}

function toHex(c: Rgb): string {
	const byte = (v: number) => Math.max(0, Math.min(255, Math.round(v * 255))).toString(16).padStart(2, "0")
	return `#${byte(c.r)}${byte(c.g)}${byte(c.b)}`
}

function relLum(c: Rgb): number {
	const lin = (x: number) => (x <= 0.03928 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4))
	return 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b)
}

export function contrastRatioHex(a: string, b: string): number {
	const la = relLum(parseHex(a))
	const lb = relLum(parseHex(b))
	const hi = Math.max(la, lb)
	const lo = Math.min(la, lb)
	return (hi + 0.05) / (lo + 0.05)
}

export function blendOverHex(fgHex: string, bgHex: string, alpha: number): string {
	const f = parseHex(fgHex)
	const b = parseHex(bgHex)
	const a = Math.max(0, Math.min(1, alpha))
	return toHex({
		r: f.r * a + b.r * (1 - a),
		g: f.g * a + b.g * (1 - a),
		b: f.b * a + b.b * (1 - a),
	})
}

/**
 * Nudges `fgHex` toward white (on dark backgrounds) or black (on light
 * backgrounds) until contrast >= `minRatio`. Returns `fgHex` unchanged when it
 * already passes.
 */
export function ensureMinContrastHex(fgHex: string, bgHex: string, minRatio: number): string {
	if (contrastRatioHex(fgHex, bgHex) >= minRatio) return fgHex
	const fg = parseHex(fgHex)
	const target = contrastRatioHex("#ffffff", bgHex) >= contrastRatioHex("#000000", bgHex)
		? { r: 1, g: 1, b: 1 }
		: { r: 0, g: 0, b: 0 }
	for (let step = 1; step <= 20; step++) {
		const a = step * 0.05
		const cand = {
			r: target.r * a + fg.r * (1 - a),
			g: target.g * a + fg.g * (1 - a),
			b: target.b * a + fg.b * (1 - a),
		}
		if (contrastRatioHex(toHex(cand), bgHex) >= minRatio) {
			return toHex(cand)
		}
	}
	return toHex(target)
}

export function ensureMinContrastAcrossBgs(fgHex: string, bgs: string[], minRatio: number): string {
	let out = fgHex
	for (const bg of bgs) {
		out = ensureMinContrastHex(out, bg, minRatio)
	}
	return out
}
