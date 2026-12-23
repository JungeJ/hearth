import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
	GET: vi.fn(),
	POST: vi.fn(),
	PUT: vi.fn(),
	DELETE: vi.fn()
}));
vi.mock('../api/client', () => ({ api }));

import {
	addWifi,
	deletePlace,
	fetchPlaces,
	fetchStats,
	fetchWifi,
	removeWifi,
	savePlace
} from './places';

beforeEach(() => vi.resetAllMocks());

const input = {
	name: ' Home ',
	lat: 52.1,
	lon: 4.2,
	radius: 150,
	icon: 'star',
	audience: 'all' as const,
	memberIds: [] as string[]
};

describe('savePlace', () => {
	it('creates with a trimmed name and the API field names', async () => {
		api.POST.mockResolvedValue({ data: { id: 'p1' }, response: { status: 201 } });
		expect(await savePlace('f1', input)).toEqual({ place: { id: 'p1' } });
		expect(api.POST).toHaveBeenCalledWith('/families/{id}/places', {
			params: { path: { id: 'f1' } },
			body: {
				name: 'Home',
				lat: 52.1,
				lon: 4.2,
				radius_m: 150,
				icon: 'star',
				audience: 'all',
				member_ids: []
			}
		});
	});
	it('updates when given an id', async () => {
		api.PUT.mockResolvedValue({ data: { id: 'p1' }, response: { status: 200 } });
		await savePlace('f1', { ...input, icon: 'rocket' }, 'p1');
		expect(api.PUT).toHaveBeenCalledWith('/places/{id}', {
			params: { path: { id: 'p1' } },
			body: expect.objectContaining({ icon: 'pin' })
		});
	});
	it('sends the audience, and no ids for everyone', async () => {
		api.POST.mockResolvedValue({ data: { id: 'p1' }, response: { status: 201 } });
		await savePlace('f1', { ...input, audience: 'some', memberIds: ['u1'] });
		expect(api.POST).toHaveBeenLastCalledWith('/families/{id}/places', {
			params: { path: { id: 'f1' } },
			body: expect.objectContaining({ audience: 'some', member_ids: ['u1'] })
		});
		await savePlace('f1', { ...input, audience: 'all', memberIds: ['u1'] });
		expect(api.POST).toHaveBeenLastCalledWith('/families/{id}/places', {
			params: { path: { id: 'f1' } },
			body: expect.objectContaining({ audience: 'all', member_ids: [] })
		});
	});
	it('surfaces the server message on 400, copy on 403 and on network failure', async () => {
		api.POST.mockResolvedValue({
			error: { error: { message: 'name is required (max 60 chars)' } },
			response: { status: 400 }
		});
		expect((await savePlace('f1', input)).error).toBe('Name is required (max 60 chars)');
		api.PUT.mockResolvedValue({ error: {}, response: { status: 403 } });
		expect((await savePlace('f1', input, 'p1')).error).toMatch(/Something went wrong/);
		api.POST.mockRejectedValue(new Error('offline'));
		expect((await savePlace('f1', input)).error).toMatch(/Can’t reach/);
	});
});

describe('deletePlace', () => {
	it('reports success and failures', async () => {
		api.DELETE.mockResolvedValue({ response: { ok: true, status: 204 } });
		expect(await deletePlace('p1')).toEqual({ ok: true });
		api.DELETE.mockResolvedValue({ response: { ok: false, status: 404 }, error: {} });
		expect(await deletePlace('p1')).toMatchObject({
			ok: false,
			error: expect.stringMatching(/no longer/)
		});
		api.DELETE.mockRejectedValue(new Error('x'));
		expect(await deletePlace('p1')).toMatchObject({ ok: false });
	});
});

describe('wifi anchors', () => {
	it('fetchWifi merges anchors and suggestions, null when either fails', async () => {
		api.GET.mockImplementation(async (path: string) =>
			path.endsWith('suggestions')
				? { data: { suggestions: [{ suggestion_id: 's' }] } }
				: { data: { wifi: [{ id: 'w' }] } }
		);
		expect(await fetchWifi('p1')).toEqual({
			wifi: [{ id: 'w' }],
			suggestions: [{ suggestion_id: 's' }]
		});
		api.GET.mockResolvedValue({ error: {} });
		expect(await fetchWifi('p1')).toBeNull();
		api.GET.mockRejectedValue(new Error('x'));
		expect(await fetchWifi('p1')).toBeNull();
	});
	it('addWifi posts the suggestion id and maps failures', async () => {
		api.POST.mockResolvedValue({ data: { id: 'h' }, response: { status: 201 } });
		expect(await addWifi('p1', 'h')).toEqual({ ok: true, value: { id: 'h' } });
		expect(api.POST).toHaveBeenCalledWith('/places/{id}/wifi', {
			params: { path: { id: 'p1' } },
			body: { suggestion_id: 'h' }
		});
		api.POST.mockResolvedValue({ error: {}, response: { status: 403 } });
		expect(await addWifi('p1', 'h')).toMatchObject({
			ok: false,
			error: expect.stringMatching(/Something went wrong/)
		});
		api.POST.mockRejectedValue(new Error('x'));
		expect(await addWifi('p1', 'h')).toMatchObject({ ok: false });
	});
	it('removeWifi reports success and failure', async () => {
		api.DELETE.mockResolvedValue({ response: { ok: true, status: 204 } });
		expect(await removeWifi('p1', 'h')).toEqual({ ok: true, value: null });
		api.DELETE.mockResolvedValue({ response: { ok: false, status: 404 } });
		expect(await removeWifi('p1', 'h')).toMatchObject({ ok: false });
		api.DELETE.mockRejectedValue(new Error('x'));
		expect(await removeWifi('p1', 'h')).toMatchObject({ ok: false });
	});
});

describe('reads', () => {
	it('fetchPlaces / fetchStats return data or null', async () => {
		api.GET.mockResolvedValue({ data: { places: [{ id: 'a' }], members: [{ user_id: 'u' }] } });
		expect(await fetchPlaces('f1')).toEqual([{ id: 'a' }]);
		expect(await fetchStats('p1', '2026-12-13')).toEqual([{ user_id: 'u' }]);
		api.GET.mockResolvedValue({ error: {} });
		expect(await fetchPlaces('f1')).toBeNull();
		api.GET.mockRejectedValue(new Error('x'));
		expect(await fetchStats('p1', 'd')).toBeNull();
		expect(await fetchPlaces('f1')).toBeNull();
	});
});
