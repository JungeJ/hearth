// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest';

function mockMedia(dark: boolean, reduced = false) {
	vi.stubGlobal('matchMedia', (q: string) => ({
		matches: q.includes('dark') ? dark : q.includes('reduced-motion') ? reduced : false,
		media: q,
		addEventListener: () => {},
		removeEventListener: () => {}
	}));
}

beforeEach(() => {
	vi.resetModules();
	localStorage.clear();
	document.head.innerHTML =
		'<meta name="theme-color" content="#FAF8F6" media="(prefers-color-scheme: light)">' +
		'<meta name="theme-color" content="#141416" media="(prefers-color-scheme: dark)">';
	document.documentElement.removeAttribute('data-theme');
});

const metas = () =>
	[...document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')].map((m) => m.content);

describe('theme', () => {
	it('follows the system by default', async () => {
		mockMedia(true, true);
		const { theme } = await import('./theme.svelte');
		theme.init();
		expect(theme.pref).toBe('system');
		expect(theme.mode).toBe('dark');
		expect(theme.reducedMotion).toBe(true);
		expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
		expect(metas()).toEqual(['#FAF8F6', '#141416']);
	});

	it('persists an explicit choice and recolours the status bar', async () => {
		mockMedia(false);
		const { theme } = await import('./theme.svelte');
		theme.init();
		theme.set('dark');
		expect(localStorage.getItem('hearth.theme')).toBe('dark');
		expect(document.documentElement.dataset.theme).toBe('dark');
		expect(metas()).toEqual(['#141416', '#141416']);
		theme.set('system');
		expect(localStorage.getItem('hearth.theme')).toBeNull();
		expect(theme.mode).toBe('light');
	});

	it('restores a stored choice', async () => {
		mockMedia(false);
		localStorage.setItem('hearth.theme', 'dark');
		const { theme } = await import('./theme.svelte');
		theme.init();
		expect(theme.pref).toBe('dark');
		expect(theme.mode).toBe('dark');
	});
});
