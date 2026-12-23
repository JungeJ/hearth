import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ GET: vi.fn(), PUT: vi.fn(), DELETE: vi.fn() }));
const session = vi.hoisted(() => ({ authFetch: vi.fn() }));
vi.mock('../api/client', () => ({ api, session }));

import {
	clearHistory,
	deleteAccount,
	fetchExport,
	measureLatency,
	removeAvatar,
	reportTimeZone,
	saveBlob,
	updateDisplayName,
	updateFamily,
	uploadAvatar,
	zoneToReport
} from './settings';

beforeEach(() => vi.resetAllMocks());

describe('updateFamily / updateDisplayName', () => {
	it('sends the patch and returns the family', async () => {
		api.PUT.mockResolvedValue({ data: { id: 'f1', name: 'New' } });
		expect(await updateFamily('f1', { name: 'New' })).toEqual({ id: 'f1', name: 'New' });
		expect(api.PUT).toHaveBeenCalledWith('/families/{id}', {
			params: { path: { id: 'f1' } },
			body: { name: 'New' }
		});
	});
	it('null on failure', async () => {
		api.PUT.mockResolvedValue({ error: {} });
		expect(await updateFamily('f1', { battery_alert_pct: 0 })).toBeNull();
		api.PUT.mockRejectedValue(new Error('offline'));
		expect(await updateFamily('f1', {})).toBeNull();
		expect(await updateDisplayName('x')).toBeNull();
	});
	it('trims the display name', async () => {
		api.PUT.mockResolvedValue({ data: { id: 'u' } });
		await updateDisplayName('  Ann ');
		expect(api.PUT).toHaveBeenCalledWith('/me', { body: { display_name: 'Ann' } });
	});
});

describe('avatar', () => {
	it('uploads with the blob type and reports status', async () => {
		session.authFetch.mockResolvedValue({ status: 204 });
		expect(await uploadAvatar(new Blob(['x'], { type: 'image/png' }))).toEqual({ ok: true });
		const req = session.authFetch.mock.calls[0][0] as Request;
		expect(req.method).toBe('PUT');
		expect(req.url).toMatch(/\/api\/v1\/me\/avatar$/);
		expect(req.headers.get('content-type')).toBe('image/png');
		session.authFetch.mockResolvedValue({ status: 413 });
		expect(await uploadAvatar(new Blob(['x']))).toEqual({ ok: false, status: 413 });
		session.authFetch.mockRejectedValue(new Error('x'));
		expect(await uploadAvatar(new Blob(['x']))).toEqual({ ok: false, status: 0 });
	});
	it('removes', async () => {
		api.DELETE.mockResolvedValue({ response: { ok: true } });
		expect(await removeAvatar()).toBe(true);
		api.DELETE.mockRejectedValue(new Error('x'));
		expect(await removeAvatar()).toBe(false);
	});
});

describe('fetchExport', () => {
	it('returns the blob or null', async () => {
		const blob = new Blob(['<gpx/>']);
		session.authFetch.mockResolvedValue({ ok: true, blob: async () => blob });
		expect(await fetchExport('u 1', 'gpx')).toBe(blob);
		expect((session.authFetch.mock.calls[0][0] as Request).url).toMatch(
			/members\/u%201\/export\?format=gpx$/
		);
		session.authFetch.mockResolvedValue({ ok: false });
		expect(await fetchExport('u', 'json')).toBeNull();
		session.authFetch.mockRejectedValue(new Error('x'));
		expect(await fetchExport('u', 'json')).toBeNull();
	});
});

describe('clearHistory / deleteAccount', () => {
	it('passes whole-second bounds', async () => {
		api.DELETE.mockResolvedValue({ response: { status: 204 } });
		expect(await clearHistory({ from: 10.2, to: 20.1 })).toEqual({ ok: true });
		expect(api.DELETE).toHaveBeenCalledWith('/me/locations', {
			params: { query: { from: 10, to: 21 } }
		});
		api.DELETE.mockResolvedValue({ response: { status: 400 } });
		expect(await clearHistory({ from: 1, to: 2 })).toEqual({ ok: false, status: 400 });
		api.DELETE.mockRejectedValue(new Error('x'));
		expect(await clearHistory({ from: 1, to: 2 })).toEqual({ ok: false, status: 0 });
	});
	it('delete account surfaces 403', async () => {
		api.DELETE.mockResolvedValue({ response: { status: 204 } });
		expect(await deleteAccount('pw')).toEqual({ ok: true });
		expect(api.DELETE).toHaveBeenCalledWith('/me', { body: { password: 'pw' } });
		api.DELETE.mockResolvedValue({ response: { status: 403 } });
		expect(await deleteAccount('bad')).toEqual({ ok: false, status: 403 });
		api.DELETE.mockRejectedValue(new Error('x'));
		expect(await deleteAccount('pw')).toEqual({ ok: false, status: 0 });
	});
});

describe('measureLatency', () => {
	it('times the request', async () => {
		api.GET.mockResolvedValue({ response: { ok: true } });
		const ticks = [100, 124.4];
		expect(await measureLatency(() => ticks.shift()!)).toBe(24);
		api.GET.mockResolvedValue({ response: { ok: false } });
		expect(await measureLatency()).toBeNull();
		api.GET.mockRejectedValue(new Error('x'));
		expect(await measureLatency()).toBeNull();
	});
});

describe('saveBlob', () => {
	it('clicks a download link', () => {
		const click = vi.fn();
		const a = { click, remove: vi.fn(), href: '', download: '' };
		vi.stubGlobal('document', {
			createElement: () => a,
			body: { appendChild: vi.fn() }
		});
		vi.stubGlobal('URL', { createObjectURL: () => 'blob:x', revokeObjectURL: vi.fn() });
		vi.useFakeTimers();
		saveBlob(new Blob(['x']), 'f.gpx');
		expect(a.download).toBe('f.gpx');
		expect(click).toHaveBeenCalled();
		vi.runAllTimers();
		vi.useRealTimers();
		vi.unstubAllGlobals();
	});
});

describe('time zone', () => {
	it('reports the browser zone only when it differs', () => {
		expect(zoneToReport('UTC', 'Europe/Amsterdam')).toBe('Europe/Amsterdam');
		expect(zoneToReport('Europe/Amsterdam', 'Europe/Amsterdam')).toBeNull();
		expect(zoneToReport('UTC', undefined)).toBeNull();
	});
	it('ignores a bare UTC (browsers that hide the zone)', () => {
		for (const z of ['UTC', 'GMT', 'Etc/UTC'])
			expect(zoneToReport('Europe/Amsterdam', z)).toBeNull();
	});
	it('sends it and survives failures', async () => {
		const spy = vi
			.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions')
			.mockReturnValue({ timeZone: 'Europe/Amsterdam' } as Intl.ResolvedDateTimeFormatOptions);
		api.PUT.mockResolvedValue({ data: { id: 'u', tz: 'Europe/Amsterdam' } });
		expect(await reportTimeZone('UTC')).toEqual({ id: 'u', tz: 'Europe/Amsterdam' });
		expect(api.PUT).toHaveBeenCalledWith('/me', { body: { tz: 'Europe/Amsterdam' } });
		api.PUT.mockRejectedValue(new Error('offline'));
		expect(await reportTimeZone('UTC')).toBeNull();
		api.PUT.mockClear();
		expect(await reportTimeZone('Europe/Amsterdam')).toBeNull();
		expect(api.PUT).not.toHaveBeenCalled();
		spy.mockRestore();
	});
});
