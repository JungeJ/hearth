import { describe, expect, it } from 'vitest';
import { avatarInk } from './ink';

function lum(h: string) {
	const [r, g, b] = [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255);
	const f = (c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
	return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}
const ratio = (a: string, b: string) => {
	const [x, y] = [lum(a), lum(b)];
	return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};

describe('avatarInk', () => {
	it.each(['#4c6ef5', '#e8703a', '#d9a406', '#2e9e6b', '#c85a28', '#ffffff', '#000000'])(
		'%s reaches AA contrast',
		(c) => {
			const full = c.length === 4 ? '#' + [...c.slice(1)].map((x) => x + x).join('') : c;
			const { bg, fg } = avatarInk(c);
			const fgFull = fg.length === 4 ? '#' + [...fg.slice(1)].map((x) => x + x).join('') : fg;
			expect(ratio(bg, fgFull)).toBeGreaterThanOrEqual(4.5);
			expect(full).toBeTruthy();
		}
	);
	it('keeps dark ink on light colours and darkens mid-tones for white ink', () => {
		expect(avatarInk('#d9a406')).toEqual({ bg: '#d9a406', fg: '#141416' });
		const mid = avatarInk('#4c6ef5');
		expect(mid.fg).toBe('#ffffff');
		expect(mid.bg).not.toBe('#4c6ef5');
	});
	it('leaves non-hex colours alone', () => {
		expect(avatarInk('var(--accent)')).toEqual({ bg: 'var(--accent)', fg: '#ffffff' });
	});
});
