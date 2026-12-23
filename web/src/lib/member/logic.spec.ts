import { describe, expect, it } from 'vitest';
import type { LocationPoint, TimelineBlock } from '../api/types';
import {
	atEnd,
	blockIndexAt,
	dayLabel,
	emptyDayTitle,
	gapLabel,
	lastIndexAtOrBefore,
	nextStop,
	replayCursor,
	replayPlan,
	replayStops,
	scrubPosition,
	splitTrail,
	stepDay,
	timelineRows
} from './logic';

const P = (t: number, lat: number, lon: number): LocationPoint =>
	({ lat, lon, recorded_at: t, accuracy_m: 5 }) as LocationPoint;
const B = (from: number, to: number, name?: string): TimelineBlock =>
	({ from, to, place: name ? { id: name, name, icon: 'home' } : null }) as unknown as TimelineBlock;

describe('scrubPosition', () => {
	const pts = [P(0, 0, 0), P(100, 1, 1), P(10000, 2, 2)];
	it('indexes by time', () => {
		expect(lastIndexAtOrBefore(pts, -5)).toBe(-1);
		expect(lastIndexAtOrBefore(pts, 100)).toBe(1);
		expect(lastIndexAtOrBefore(pts, 5000)).toBe(1);
	});
	it('interpolates on a trip, snaps across long gaps', () => {
		expect(scrubPosition(pts, 50)).toMatchObject({ lat: 0.5, lon: 0.5, interpolated: true });
		// 400 s after p1, next fix is far away: snap to the nearest point (p1).
		expect(scrubPosition(pts, 500)).toMatchObject({ lat: 1, idx: 1, interpolated: false });
		expect(scrubPosition(pts, 9900)).toMatchObject({ lat: 2, idx: 2 });
	});
	it('clamps before/after the data and handles empty', () => {
		expect(scrubPosition(pts, -10)).toMatchObject({ idx: 0, lat: 0 });
		expect(scrubPosition(pts, 99999)).toMatchObject({ idx: 2 });
		expect(scrubPosition([], 1)).toBeNull();
	});
});

describe('blocks and trail', () => {
	it('finds the block at t', () => {
		const bl = [B(0, 10, 'Home'), B(10, 20)];
		expect(blockIndexAt(bl, 5)).toBe(0);
		expect(blockIndexAt(bl, 10)).toBe(1);
		expect(blockIndexAt(bl, 20)).toBe(-1);
	});
	it('splits the trail at the cursor, joined at the last drawn point', () => {
		const pts = [P(0, 0, 0), P(10, 1, 1), P(20, 2, 2)];
		expect(splitTrail(pts, null).future).toHaveLength(0);
		const s = splitTrail(pts, 12);
		expect(s.done).toHaveLength(2);
		expect(s.future.map((p) => p.recorded_at)).toEqual([10, 20]);
		expect(splitTrail(pts, 99).future).toHaveLength(0);
		expect(splitTrail(pts, -1).done).toHaveLength(0);
		expect(splitTrail(pts, -1).future).toHaveLength(3);
	});
});

describe('replay clock', () => {
	it('restarts from the beginning at the end, else continues proportionally', () => {
		expect(atEnd(null, 0, 1000)).toBe(true);
		expect(atEnd(999, 0, 1000)).toBe(true);
		expect(replayPlan(1000, 0, 1000, 1)).toEqual({ from: 0, durationMs: 8000 });
		expect(replayPlan(null, 0, 1000, 2)).toEqual({ from: 0, durationMs: 4000 });
		expect(replayPlan(500, 0, 1000, 1)).toEqual({ from: 500, durationMs: 4000 });
		expect(replayPlan(900, 0, 1000, 2).durationMs).toBe(600);
	});
	it('advances linearly and finishes', () => {
		const plan = { from: 0, durationMs: 8000 };
		expect(replayCursor(plan, 1000, 4000)).toEqual({ cursor: 500, done: false });
		expect(replayCursor(plan, 1000, 9000)).toEqual({ cursor: 1000, done: true });
		expect(replayCursor(plan, 1000, -1).cursor).toBe(0);
	});
	it('reduced-motion stops visit block starts', () => {
		const stops = replayStops([B(0, 10, 'Home'), B(10, 20), B(20, 30, 'School')], 0, 30);
		expect(stops).toEqual([0, 10, 20, 30]);
		expect(nextStop(stops, null)).toBe(0);
		expect(nextStop(stops, 10)).toBe(20);
		expect(nextStop(stops, 30)).toBeNull();
	});
});

describe('timelineRows', () => {
	it('labels trips with distance, marks the open block and adds gaps', () => {
		const blocks = [B(0, 1000, 'Home'), B(1000, 1600), B(1600, 20000, 'School')];
		const pts = [
			P(0, 52, 4),
			P(1000, 52, 4),
			P(1300, 52.01, 4),
			P(1600, 52.02, 4),
			P(20000, 52.02, 4)
		];
		const rows = timelineRows(blocks, pts, 20000, true);
		expect(rows.map((r) => r.kind)).toEqual(['stay', 'trip', 'stay']);
		const trip = rows[1];
		expect(trip.kind === 'trip' && trip.distanceM).toBeGreaterThan(2000);
		expect(rows[2]).toMatchObject({ open: true });
		// A long silence while away from any place is a gap row; inside a stay it is not.
		const away = timelineRows([B(0, 30000)], [P(0, 1, 1), P(20000, 1, 1)], 30000, false);
		expect(away.map((r) => r.kind)).toEqual(['trip', 'gap']);
	});
});

describe('copy', () => {
	it('labels days and empty states', () => {
		expect(dayLabel('2026-11-12', false)).toBe('Thu 12');
		expect(dayLabel('2026-11-12', true)).toBe('Today');
		expect(emptyDayTitle('2026-11-10', false)).toBe(
			'No location history recorded on Tuesday 10 Nov'
		);
		expect(emptyDayTitle('2026-11-10', true)).toMatch(/yet today/);
		expect(gapLabel(0, 3 * 3600 + 45 * 60)).toBe('No updates · 3 h 45 m');
	});
	it('steps through days and clamps', () => {
		const d = ['a', 'b', 'c'];
		expect(stepDay(d, 'b', -1)).toBe('a');
		expect(stepDay(d, 'a', -1)).toBe('a');
		expect(stepDay(d, 'c', 1)).toBe('c');
		expect(stepDay(d, 'zzz', 1)).toBe('c');
	});
});
