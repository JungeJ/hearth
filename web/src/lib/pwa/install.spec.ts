// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { detectPlatform } from './install.svelte';

const IPHONE =
	'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';
const PIXEL =
	'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36';
const IPAD_DESKTOP_UA =
	'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15';

describe('detectPlatform', () => {
	it.each([
		[IPHONE, 0, 'ios'],
		[IPAD_DESKTOP_UA, 5, 'ios'],
		[IPAD_DESKTOP_UA, 0, 'other'],
		[PIXEL, 5, 'android'],
		['Mozilla/5.0 (X11; Linux x86_64)', 0, 'other']
	])('%#', (ua, touch, p) => {
		expect(detectPlatform(ua, touch)).toBe(p);
	});
});

describe('installGuide', () => {
	beforeEach(() => {
		vi.resetModules();
		vi.useFakeTimers();
		localStorage.clear();
		vi.stubGlobal('matchMedia', (q: string) => ({ matches: false, media: q }));
		Object.defineProperty(navigator, 'userAgent', { value: PIXEL, configurable: true });
	});
	afterEach(() => {
		vi.useRealTimers();
		vi.unstubAllGlobals();
	});

	it('appears after a beat in a mobile browser tab and snoozes on dismiss', async () => {
		const { installGuide } = await import('./install.svelte');
		installGuide.init();
		expect(installGuide.platform).toBe('android');
		expect(installGuide.visible).toBe(false);
		vi.advanceTimersByTime(1600);
		expect(installGuide.visible).toBe(true);
		installGuide.dismiss();
		expect(installGuide.visible).toBe(false);
		expect(Number(localStorage.getItem('hearth.installGuide.dismissedAt'))).toBeGreaterThan(0);

		const again = (await import('./install.svelte')).installGuide;
		again.init();
		vi.advanceTimersByTime(1600);
		expect(again.visible).toBe(false);
		again.open();
		expect(again.visible).toBe(true);
	});

	it('uses the native install prompt when Chrome offers one', async () => {
		const { installGuide } = await import('./install.svelte');
		installGuide.init();
		const prompt = vi.fn(async () => {});
		const ev = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
			prompt,
			userChoice: Promise.resolve({ outcome: 'accepted' })
		});
		dispatchEvent(ev);
		expect(ev.defaultPrevented).toBe(true);
		expect(installGuide.canPrompt).toBe(true);
		installGuide.open(true);
		await installGuide.prompt();
		expect(prompt).toHaveBeenCalled();
		expect(installGuide.canPrompt).toBe(false);
		expect(installGuide.visible).toBe(false);
		await installGuide.prompt(); // no deferred prompt left: no-op
	});

	it('never shows when already installed', async () => {
		vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('standalone'), media: q }));
		const { installGuide } = await import('./install.svelte');
		installGuide.init();
		vi.advanceTimersByTime(5000);
		expect(installGuide.visible).toBe(false);
		installGuide.open();
		expect(installGuide.visible).toBe(false);
	});
});
