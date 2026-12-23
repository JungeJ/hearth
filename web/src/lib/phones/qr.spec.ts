import { describe, expect, it } from 'vitest';
import { qrPath } from './qr';

describe('qrPath', () => {
	it('returns a square viewBox including the quiet zone', () => {
		const a = qrPath('hello', 0);
		const b = qrPath('hello', 2);
		expect(b.size).toBe(a.size + 4);
	});

	it('emits only horizontal run rectangles as one path', () => {
		const { d } = qrPath('owntracks:///config?inline=abc');
		expect(d.startsWith('M')).toBe(true);
		expect(d).toMatch(/^(M\d+ \d+h\d+v1h-\d+z)+$/);
	});

	it('is deterministic and differs between inputs', () => {
		expect(qrPath('a')).toEqual(qrPath('a'));
		expect(qrPath('a').d).not.toBe(qrPath('b').d);
	});

	it('keeps every run inside the viewBox', () => {
		const { size, d } = qrPath('x'.repeat(200));
		for (const m of d.matchAll(/M(\d+) (\d+)h(\d+)/g)) {
			expect(Number(m[1]) + Number(m[3])).toBeLessThanOrEqual(size);
			expect(Number(m[2]) + 1).toBeLessThanOrEqual(size);
		}
	});
});
