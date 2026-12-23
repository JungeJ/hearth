// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
	effectiveSource,
	inBounds,
	parseMapSource,
	parsePrivateMap,
	privateRequestTransform
} from './source';

describe('map source logic', () => {
	it('defaults to online and only accepts "private"', () => {
		expect(parseMapSource(null)).toBe('online');
		expect(parseMapSource(undefined)).toBe('online');
		expect(parseMapSource('')).toBe('online');
		expect(parseMapSource('weird')).toBe('online');
		expect(parseMapSource('online')).toBe('online');
		expect(parseMapSource('private')).toBe('private');
	});

	it('falls back to online when the private map is unavailable', () => {
		expect(effectiveSource('private', false)).toBe('online');
		expect(effectiveSource('private', true)).toBe('private');
		expect(effectiveSource('online', true)).toBe('online');
		expect(effectiveSource('online', false)).toBe('online');
	});

	it('parses private_map from /config defensively', () => {
		expect(parsePrivateMap(undefined)).toEqual({ available: false, bounds: null, updatedAt: null });
		expect(parsePrivateMap({})).toEqual({ available: false, bounds: null, updatedAt: null });
		expect(
			parsePrivateMap({ private_map: { available: false, bounds: [1, 2, 3, 4] } }).bounds
		).toBe(null);
		expect(
			parsePrivateMap({
				private_map: { available: true, bounds: [3, 50, 7, 54], updated_at: '2026-12-14T10:00:00Z' }
			})
		).toEqual({ available: true, bounds: [3, 50, 7, 54], updatedAt: '2026-12-14T10:00:00Z' });
		expect(
			parsePrivateMap({ private_map: { available: true, bounds: [1, 2], updated_at: 5 } })
		).toEqual({
			available: true,
			bounds: null,
			updatedAt: null
		});
	});

	it('checks whether a centre is inside the bounds', () => {
		const b: [number, number, number, number] = [3, 50.5, 7.5, 53.5];
		expect(inBounds(4.89, 52.37, b)).toBe(true);
		expect(inBounds(2.35, 48.85, b)).toBe(false); // Paris
		expect(inBounds(4.89, 54, b)).toBe(false);
		expect(inBounds(0, 0, null)).toBe(true);
	});

	it('adds the token to Hearth private-map requests only', () => {
		const t = privateRequestTransform('https://h.example', () => 'tok');
		expect(t('https://h.example/map/private/tiles.json')).toEqual({
			url: 'https://h.example/map/private/tiles.json',
			headers: { Authorization: 'Bearer tok' }
		});
		expect(t('https://h.example/map/private/3/4/5.pbf').headers).toBeDefined();
		expect(t('https://tiles.openfreemap.org/planet')).toEqual({
			url: 'https://tiles.openfreemap.org/planet'
		});
		expect(t('https://evil.example/map/private/tiles.json').headers).toBeUndefined();
		expect(t('https://h.example/api/v1/me').headers).toBeUndefined();
		expect(
			privateRequestTransform('https://h.example', () => null)('https://h.example/map/private/x')
				.headers
		).toBeUndefined();
	});
});

const get = vi.fn();
vi.mock('../api/client', () => ({ api: { GET: (...a: unknown[]) => get(...a) } }));

describe('mapSource store', () => {
	beforeEach(() => {
		vi.resetModules();
		localStorage.clear();
		get.mockReset();
	});

	it('is online by default and persists the choice per device', async () => {
		const { mapSource } = await import('./source.svelte');
		expect(mapSource.pref).toBe('online');
		mapSource.set('private');
		expect(localStorage.getItem('hearth.mapSource')).toBe('private');
		mapSource.set('online');
		expect(localStorage.getItem('hearth.mapSource')).toBeNull();
	});

	it('restores a stored choice but stays online until the server offers the map', async () => {
		localStorage.setItem('hearth.mapSource', 'private');
		get.mockResolvedValue({
			data: { private_map: { available: false, bounds: null, updated_at: null } }
		});
		const { mapSource } = await import('./source.svelte');
		expect(mapSource.pref).toBe('private');
		expect(mapSource.effective).toBe('online');
		await mapSource.whenReady();
		expect(mapSource.effective).toBe('online');
		get.mockResolvedValue({
			data: {
				private_map: { available: true, bounds: [3, 50, 7, 54], updated_at: '2026-12-14T10:00:00Z' }
			}
		});
		await mapSource.load(true);
		expect(mapSource.effective).toBe('private');
		expect(mapSource.info.bounds).toEqual([3, 50, 7, 54]);
	});

	it('whenReady waits for /config only when private is chosen; failures mean online', async () => {
		const { mapSource } = await import('./source.svelte');
		await mapSource.whenReady();
		expect(get).not.toHaveBeenCalled();
		mapSource.set('private');
		get.mockRejectedValue(new Error('offline'));
		await mapSource.whenReady();
		expect(get).toHaveBeenCalledTimes(1);
		expect(mapSource.effective).toBe('online');
		await mapSource.whenReady(); // memoised
		expect(get).toHaveBeenCalledTimes(1);
	});
});
