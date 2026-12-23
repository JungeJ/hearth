// Readable initials on a server-assigned avatar colour (WCAG AA, 4.5:1 for text).
// Light colours get dark ink; mid-tones get darkened until white ink passes.

const DARK = '#141416';
const WHITE = '#ffffff';
const TARGET = 4.6; // a little above 4.5 so filters (saturate) cannot tip it under

function parseHex(c: string): [number, number, number] | null {
	const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(c.trim());
	if (!m) return null;
	const h = m[1].length === 3 ? [...m[1]].map((x) => x + x).join('') : m[1];
	return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16)) as [number, number, number];
}

function luminance([r, g, b]: [number, number, number]): number {
	const f = (v: number) => {
		const c = v / 255;
		return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
	};
	return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

const contrast = (a: number, b: number) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
const LUM_DARK = luminance([0x14, 0x14, 0x16]);

const hex = (rgb: number[]) =>
	'#' + rgb.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');

/** Background + text colour for initials on `color`. Non-hex input (CSS vars) keeps white ink. */
export function avatarInk(color: string): { bg: string; fg: string } {
	let rgb = parseHex(color);
	if (!rgb) return { bg: color, fg: WHITE };
	if (contrast(luminance(rgb), LUM_DARK) >= TARGET) return { bg: color, fg: DARK };
	for (let i = 0; i < 40 && contrast(luminance(rgb), 1) < TARGET; i++)
		rgb = rgb.map((v) => v * 0.96) as [number, number, number];
	return { bg: hex(rgb), fg: WHITE };
}
