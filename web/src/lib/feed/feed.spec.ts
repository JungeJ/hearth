import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ GET: vi.fn() }));
vi.mock('../api/client', () => ({ api }));

import { fetchFeed, markFeedRead } from './feed';

beforeEach(() => vi.resetAllMocks());

describe('fetchFeed', () => {
	it('maps the page and only sends mark_read when asked', async () => {
		api.GET.mockResolvedValue({ data: { entries: [{ id: 1 }], unread_count: 3 } });
		expect(await fetchFeed('f1', 50)).toEqual({ entries: [{ id: 1 }], unread: 3 });
		expect(api.GET).toHaveBeenLastCalledWith('/families/{id}/events', {
			params: { path: { id: 'f1' }, query: { limit: 50 } }
		});
		await fetchFeed('f1', 1, true);
		expect(api.GET).toHaveBeenLastCalledWith('/families/{id}/events', {
			params: { path: { id: 'f1' }, query: { limit: 1, mark_read: true } }
		});
	});
	it('returns null on failure', async () => {
		api.GET.mockResolvedValue({ error: {} });
		expect(await fetchFeed('f1', 50)).toBeNull();
		api.GET.mockRejectedValue(new Error('offline'));
		expect(await fetchFeed('f1', 50)).toBeNull();
		expect(await markFeedRead('f1')).toBe(false);
	});
	it('marks read', async () => {
		api.GET.mockResolvedValue({ data: { entries: [], unread_count: 0 } });
		expect(await markFeedRead('f1')).toBe(true);
	});
});
