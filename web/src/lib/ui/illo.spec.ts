import { describe, expect, it } from 'vitest';
import { ILLO, themeSvg } from './illo';
import { ICONS, iconSvg } from './icons';

describe('themeSvg', () => {
	it('maps palette colours to CSS variables and makes the svg fluid', () => {
		const out = themeSvg(
			'<svg width="200" height="160" viewBox="0 0 200 160"><path fill="#e8703a" stroke="#2B2B2E" d="M0 0"/><circle fill="#123456"/></svg>'
		);
		expect(out).toContain('style="fill:var(--accent);stroke:var(--text-primary)"');
		expect(out).toContain('fill="#123456"');
		expect(out).toContain('width="100%"');
		expect(out).not.toContain('height="160"');
	});
	it('bundled illustrations contain no hard-coded palette colours', () => {
		for (const svg of Object.values(ILLO)) {
			expect(svg).toMatch(/^<svg/);
			expect(svg).not.toMatch(/="#(2B2B2E|E8703A|F1EDE8|FAF8F6)"/i);
		}
	});
});

describe('icons', () => {
	it('every icon renders as a stroked 24px svg', () => {
		for (const name of Object.keys(ICONS)) {
			const svg = iconSvg(name as keyof typeof ICONS);
			expect(svg).toContain('viewBox="0 0 24 24"');
		}
	});
});
