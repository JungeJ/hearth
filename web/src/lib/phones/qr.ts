// Client-side QR rendering (uqr, MIT): the setup link never leaves the device and needs no
// images, so the strict CSP (img-src 'self') is untouched. Output is one SVG path.
import { encode } from 'uqr';

export type QrPath = { size: number; d: string };

/** Square-module QR as a single SVG path in a `size`×`size` viewBox (quiet zone included). */
export function qrPath(text: string, border = 2): QrPath {
	const { data, size: n } = encode(text, { ecc: 'L', border: 0 });
	let d = '';
	for (let y = 0; y < n; y++) {
		let x = 0;
		while (x < n) {
			if (!data[y][x]) {
				x++;
				continue;
			}
			const start = x;
			while (x < n && data[y][x]) x++;
			d += `M${start + border} ${y + border}h${x - start}v1h${-(x - start)}z`;
		}
	}
	return { size: n + border * 2, d };
}
