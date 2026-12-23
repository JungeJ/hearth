// A tiny PMTiles v3 archive (one empty gzip-compressed MVT tile at z0) for tests; plain ESM so both
// Playwright specs and scripts can use it. Bounds default to the Netherlands.
import { gzipSync } from 'node:zlib';

export function tinyPMTiles({ bounds = [3.0, 50.5, 7.5, 53.5], maxZoom = 5 } = {}) {
	const tile = gzipSync(Buffer.alloc(0));
	/** @param {number} n */
	const uv = (n) => {
		const out = [];
		while (n >= 0x80) {
			out.push((n & 0x7f) | 0x80);
			n = Math.floor(n / 128);
		}
		out.push(n);
		return out;
	};
	// directory: 1 entry; tile id 0, run length 1, length, offset 0 (+1)
	const dir = Buffer.from([...uv(1), ...uv(0), ...uv(1), ...uv(tile.length), ...uv(1)]);
	const meta = Buffer.from(JSON.stringify({ name: 'fixture' }));
	const h = Buffer.alloc(127);
	h.write('PMTiles', 0, 'latin1');
	h[7] = 3;
	const rootOff = 127;
	const metaOff = rootOff + dir.length;
	const dataOff = metaOff + meta.length;
	h.writeBigUInt64LE(BigInt(rootOff), 8);
	h.writeBigUInt64LE(BigInt(dir.length), 16);
	h.writeBigUInt64LE(BigInt(metaOff), 24);
	h.writeBigUInt64LE(BigInt(meta.length), 32);
	h.writeBigUInt64LE(BigInt(dataOff), 56);
	h.writeBigUInt64LE(BigInt(tile.length), 64);
	h[97] = 1; // internal compression: none
	h[98] = 2; // tile compression: gzip
	h[99] = 1; // MVT
	h[100] = 0;
	h[101] = maxZoom;
	const [w, s, e, n] = bounds;
	h.writeInt32LE(Math.round(w * 1e7), 102);
	h.writeInt32LE(Math.round(s * 1e7), 106);
	h.writeInt32LE(Math.round(e * 1e7), 110);
	h.writeInt32LE(Math.round(n * 1e7), 114);
	h[118] = 6;
	h.writeInt32LE(Math.round(((w + e) / 2) * 1e7), 119);
	h.writeInt32LE(Math.round(((s + n) / 2) * 1e7), 123);
	return Buffer.concat([h, dir, meta, tile]);
}
