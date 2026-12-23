import { describe, expect, it, vi } from 'vitest';

const GET = vi.fn();
vi.mock('../api/client', () => ({ api: { GET: (...a: unknown[]) => GET(...a) } }));
const { fetchLast24h } = await import('./history');

describe('fetchLast24h', () => {
	it('asks for the 24 h window and sorts the points', async () => {
		GET.mockResolvedValueOnce({ data: { points: [{ recorded_at: 5 }, { recorded_at: 2 }] } });
		const pts = await fetchLast24h('u1', 100000);
		expect(pts?.map((p) => p.recorded_at)).toEqual([2, 5]);
		expect(GET).toHaveBeenCalledWith('/members/{uid}/history', {
			params: {
				path: { uid: 'u1' },
				query: { from: 100000 - 86400, to: 100000, max_points: 1000 }
			}
		});
	});
	it('returns null on failure', async () => {
		GET.mockResolvedValueOnce({ error: { message: 'x' } });
		expect(await fetchLast24h('u1', 1)).toBeNull();
	});
});
