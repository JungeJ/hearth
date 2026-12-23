import { describe, expect, it, vi } from 'vitest';
import type { LocationPoint, TimelineBlock } from '../api/types';
import { offsetM } from '../format/geo';

const GET = vi.fn();
vi.mock('../api/client', () => ({ api: { GET: (...a: unknown[]) => GET(...a) } }));

const {
	blockTone,
	cleanTrack,
	dayStats,
	dropEmptyTrips,
	fetchDay,
	nearestPointIndex,
	pathDistance
} = await import('./day');

const o = { lat: 52.37, lon: 4.89 };
const pt = (t: number, northM: number, acc = 5): LocationPoint =>
	({ ...offsetM(o, northM, 0), recorded_at: t, accuracy_m: acc }) as LocationPoint;
const block = (from: number, to: number, place?: { id: string; icon?: string }): TimelineBlock =>
	({ from, to, place: place ? { name: place.id, ...place } : null }) as unknown as TimelineBlock;

describe('pathDistance', () => {
	it('sums real hops and ignores jitter below accuracy / 25 m', () => {
		const pts = [pt(0, 0), pt(1, 10), pt(2, 20), pt(3, 520), pt(4, 530, 80), pt(5, 1530)];
		// hops: 10 (jitter), 10 (jitter), 500, 10 (jitter), 1000
		expect(pathDistance(pts)).toBeCloseTo(1500, -1);
		expect(pathDistance([])).toBe(0);
	});
});

describe('dayStats', () => {
	it('counts time at places, distinct places and trips', () => {
		const s = dayStats(
			[
				block(0, 3600, { id: 'home', icon: 'home' }),
				block(3600, 4200),
				block(4200, 9600, { id: 'school', icon: 'school' }),
				block(9600, 9900),
				block(9900, 12000, { id: 'home', icon: 'home' })
			],
			[pt(0, 0), pt(1, 1000)]
		);
		expect(s).toEqual({
			atPlacesSec: 3600 + 5400 + 2100,
			placesVisited: 2,
			distanceM: expect.any(Number),
			trips: 2
		});
		expect(s.distanceM).toBeCloseTo(1000, -1);
	});
});

describe('blockTone', () => {
	it.each([
		[undefined, 'transit'],
		[{ id: 'h', icon: 'home' }, 'home'],
		[{ id: 's', icon: 'school' }, 'routine'],
		[{ id: 'w', icon: 'work' }, 'routine'],
		[{ id: 'g', icon: 'gym' }, 'other'],
		[{ id: 'x' }, 'other']
	])('%o → %s', (place, tone) => {
		expect(blockTone(block(0, 1, place))).toBe(tone);
	});
});

describe('nearestPointIndex', () => {
	const pts = [pt(100, 0), pt(200, 0), pt(300, 0)];
	it.each([
		[0, 0],
		[149, 0],
		[151, 1],
		[200, 1],
		[260, 2],
		[999, 2]
	])('t=%i → %i', (t, i) => {
		expect(nearestPointIndex(pts, t)).toBe(i);
	});
	it('is -1 for no points', () => {
		expect(nearestPointIndex([], 5)).toBe(-1);
	});
});

describe('fetchDay', () => {
	it('fetches timeline + history, sorts points, caches for a minute', async () => {
		GET.mockImplementation(async (path: string) =>
			path.endsWith('/timeline')
				? { data: { blocks: [block(0, 60, { id: 'home', icon: 'home' })] } }
				: { data: { points: [pt(300, 600), pt(100, 0)] } }
		);
		const d = await fetchDay('u1', '2026-06-15', 'UTC');
		expect(d.start).toBe(Date.UTC(2026, 5, 15) / 1000);
		expect(d.points.map((p) => p.recorded_at)).toEqual([100, 300]);
		expect(d.stats.placesVisited).toBe(1);
		expect(GET).toHaveBeenCalledTimes(2);
		await fetchDay('u1', '2026-06-15', 'UTC');
		expect(GET).toHaveBeenCalledTimes(2);
		await fetchDay('u1', '2026-06-15', 'UTC', 0);
		expect(GET).toHaveBeenCalledTimes(4);
	});
	it('throws when the API errors', async () => {
		GET.mockResolvedValue({ error: { code: 'nope' } });
		await expect(fetchDay('u2', '2026-06-15', 'UTC')).rejects.toThrow('day fetch failed');
	});
});

describe('dropEmptyTrips', () => {
	it('keeps stays and trips with points, drops away blocks without any point', () => {
		const blocks = [
			block(0, 100),
			block(100, 200, { id: 'home' }),
			block(200, 300),
			block(300, 400)
		];
		const kept = dropEmptyTrips(blocks, [pt(250, 0), pt(500, 0)]);
		expect(kept.map((b) => b.from)).toEqual([100, 200]);
		expect(dropEmptyTrips([block(0, 86400)], [])).toEqual([]);
	});
});

describe('cleanTrack', () => {
	it('drops an out-and-back spike that claims good accuracy', () => {
		const pts = [pt(0, 0), pt(300, 5), pt(600, 550, 20), pt(900, 3), pt(1200, 0)];
		const out = cleanTrack(pts, []);
		expect(out.map((p) => p.recorded_at)).toEqual([0, 300, 900, 1200]);
		expect(pathDistance(out)).toBe(0);
	});

	it('drops a teleport but keeps a real trip', () => {
		const tele = [pt(0, 0), pt(10, 2000), pt(20, 2010), pt(600, 2020)];
		expect(cleanTrack(tele, []).map((p) => p.recorded_at)).toEqual([0, 600]);
		const trip = [pt(0, 0), pt(300, 600), pt(600, 1200), pt(900, 1800)];
		expect(cleanTrack(trip, [])).toHaveLength(4);
		expect(pathDistance(cleanTrack(trip, []))).toBeCloseTo(1800, -1);
	});

	it('keeps a real walk out and back (several points away)', () => {
		const walk = [pt(0, 0), pt(300, 300), pt(600, 600), pt(900, 300), pt(1200, 0)];
		expect(cleanTrack(walk, [])).toHaveLength(5);
	});

	it('pins every point of a stay to one position, so home adds no distance', () => {
		const pts = [
			pt(0, 0, 10),
			pt(600, 60, 30),
			pt(1200, 140, 150),
			pt(1800, 10, 10),
			pt(2400, 700),
			pt(3000, 1400)
		];
		const out = cleanTrack(pts, [block(0, 2000, { id: 'home', icon: 'home' }), block(2000, 3000)]);
		const stay = out.filter((p) => p.recorded_at <= 2000);
		expect(new Set(stay.map((p) => `${p.lat},${p.lon}`)).size).toBe(1);
		expect(out).toHaveLength(6);
		const d = dayStats([block(0, 2000, { id: 'home' }), block(2000, 3000)], out).distanceM;
		expect(d).toBeGreaterThan(1300);
		expect(d).toBeLessThan(1450);
	});

	it('keeps a single far point when the timeline shows an away block around it', () => {
		const pts = [pt(0, 0), pt(300, 5), pt(600, 550, 20), pt(900, 3), pt(1200, 0)];
		const away = [
			block(0, 500, { id: 'home', icon: 'home' }),
			block(500, 700),
			block(700, 1300, { id: 'home', icon: 'home' })
		];
		expect(cleanTrack(pts, away).map((p) => p.recorded_at)).toEqual([0, 300, 600, 900, 1200]);
		// A whole day at home: still a spike.
		const stay = [block(0, 1300, { id: 'home', icon: 'home' })];
		expect(cleanTrack(pts, stay).map((p) => p.recorded_at)).toEqual([0, 300, 900, 1200]);
	});

	it('leaves short tracks alone', () => {
		expect(cleanTrack([], [])).toEqual([]);
		expect(cleanTrack([pt(0, 0)], [])).toHaveLength(1);
		expect(cleanTrack([pt(0, 0), pt(60, 900)], [])).toHaveLength(2);
	});
});
