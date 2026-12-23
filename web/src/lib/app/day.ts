// Day data for the member card (expanded) and the member detail screen: /timeline + /history.
import { api } from '../api/client';
import type { LocationPoint, TimelineBlock } from '../api/types';
import { distanceM } from '../format/geo';
import { dayBounds } from '../format/tz';

export type DayStats = {
	atPlacesSec: number;
	placesVisited: number;
	distanceM: number;
	trips: number;
};

export type DayData = {
	date: string;
	start: number;
	end: number;
	blocks: TimelineBlock[];
	points: LocationPoint[];
	stats: DayStats;
};

/** A point this far (m) from both neighbours while they are close together is an out-and-back spike. */
export const SPIKE_MIN_M = 200;
/** Faster than this (m/s, ~250 km/h) between two fixes is a teleport, not travel. */
export const TELEPORT_MPS = 70;

/**
 * Remove bad fixes before drawing or measuring a day (indoor Wi-Fi/cell guesses can land hundreds
 * of metres away while claiming good accuracy):
 * - out-and-back spikes: B far from A and C while the phone was still on both sides of it (kept
 *   when the timeline shows the member left a place around B);
 * - teleports: reaching B would need > TELEPORT_MPS over more than 500 m.
 * Then, inside a stay at a place (server timeline), every point is pinned to the stay's median
 * position, so time at home draws as one dot and adds no distance. Raw points stay on the server
 * (GPX export is unfiltered).
 */
export function cleanTrack(points: LocationPoint[], blocks: TimelineBlock[]): LocationPoint[] {
	const inPlace = (t: number) => blocks.some((bl) => bl.place && t >= bl.from && t <= bl.to);
	const kept: LocationPoint[] = [];
	for (let i = 0; i < points.length; i++) {
		const b = points[i];
		const a = kept[kept.length - 1];
		const c = points[i + 1];
		if (a && c) {
			const ab = distanceM(a, b);
			const bc = distanceM(b, c);
			// The server timeline says the member actually left (B outside every stay, A or C inside one):
			// a short walk out and back is a real trip, not a bad fix.
			const realTrip =
				!inPlace(b.recorded_at) && (inPlace(a.recorded_at) || inPlace(c.recorded_at));
			const thr = Math.max(SPIKE_MIN_M, 2 * (b.accuracy_m ?? 0));
			// Only when the phone was standing still on both sides (A'≈A, C≈C'): a real walk that
			// turns around has moving neighbours.
			const still = (x?: LocationPoint, y?: LocationPoint) =>
				!x || !y || distanceM(x, y) <= Math.max(60, x.accuracy_m ?? 0, y.accuracy_m ?? 0);
			if (
				!realTrip &&
				ab > thr &&
				bc > thr &&
				distanceM(a, c) < 0.35 * Math.min(ab, bc) &&
				still(kept[kept.length - 2], a) &&
				still(c, points[i + 2])
			)
				continue;
		}
		if (a) {
			const d = distanceM(a, b);
			const dt = Math.max(1, b.recorded_at - a.recorded_at);
			if (d > 500 && d / dt > TELEPORT_MPS) continue;
		}
		kept.push(b);
	}
	const median = (xs: number[]) => {
		const v = xs.slice().sort((x, y) => x - y);
		const m = v.length >> 1;
		return v.length % 2 ? v[m] : (v[m - 1] + v[m]) / 2;
	};
	for (const bl of blocks) {
		if (!bl.place) continue;
		const idx: number[] = [];
		kept.forEach((p, i) => {
			if (p.recorded_at >= bl.from && p.recorded_at <= bl.to) idx.push(i);
		});
		if (idx.length < 2) continue;
		const lat = median(idx.map((i) => kept[i].lat));
		const lon = median(idx.map((i) => kept[i].lon));
		for (const i of idx) kept[i] = { ...kept[i], lat, lon };
	}
	return kept;
}

/** Ignore GPS jitter: only count hops longer than the fix accuracy (and ≥ 25 m). */
export function pathDistance(points: LocationPoint[]): number {
	let total = 0;
	for (let i = 1; i < points.length; i++) {
		const a = points[i - 1];
		const b = points[i];
		const d = distanceM(a, b);
		const noise = Math.max(25, a.accuracy_m ?? 0, b.accuracy_m ?? 0);
		if (d > noise) total += d;
	}
	return total;
}

export function dayStats(blocks: TimelineBlock[], points: LocationPoint[]): DayStats {
	const places = new Set<string>();
	let at = 0;
	let trips = 0;
	for (const b of blocks) {
		if (b.place) {
			places.add(b.place.id);
			at += Math.max(0, b.to - b.from);
		} else trips++;
	}
	return { atPlacesSec: at, placesVisited: places.size, distanceM: pathDistance(points), trips };
}

/**
 * The server reports "away" blocks for stretches with no data at all (e.g. midnight to the first
 * fix, or a whole empty day). A trip with no recorded point inside it is not a trip: drop it.
 */
export function dropEmptyTrips(blocks: TimelineBlock[], points: LocationPoint[]): TimelineBlock[] {
	return blocks.filter(
		(b) => b.place || points.some((p) => p.recorded_at >= b.from && p.recorded_at <= b.to)
	);
}

const cache = new Map<string, { at: number; data: DayData }>();

export async function fetchDay(
	uid: string,
	date: string,
	tz?: string,
	maxAgeMs = 60_000
): Promise<DayData> {
	const key = `${uid}|${date}`;
	const hit = cache.get(key);
	if (hit && Date.now() - hit.at < maxAgeMs) return hit.data;
	const [start, end] = dayBounds(date, tz);
	const [tl, hist] = await Promise.all([
		api.GET('/members/{uid}/timeline', { params: { path: { uid }, query: { date } } }),
		api.GET('/members/{uid}/history', {
			params: { path: { uid }, query: { from: start, to: end, max_points: 1500 } }
		})
	]);
	if (tl.error || hist.error || !tl.data || !hist.data) throw new Error('day fetch failed');
	const raw = (hist.data.points ?? []).slice().sort((a, b) => a.recorded_at - b.recorded_at);
	const points = cleanTrack(raw, tl.data.blocks ?? []);
	const blocks = dropEmptyTrips(tl.data.blocks ?? [], points);
	const data: DayData = { date, start, end, blocks, points, stats: dayStats(blocks, points) };
	cache.set(key, { at: Date.now(), data });
	return data;
}

/** Colour family of a timeline block. */
export function blockTone(b: TimelineBlock): 'home' | 'routine' | 'other' | 'transit' {
	if (!b.place) return 'transit';
	const icon = b.place.icon ?? '';
	if (icon === 'home') return 'home';
	if (icon === 'school' || icon === 'work') return 'routine';
	return 'other';
}

/** Index of the point nearest to time t (points sorted by recorded_at). */
export function nearestPointIndex(points: LocationPoint[], t: number): number {
	if (points.length === 0) return -1;
	let lo = 0;
	let hi = points.length - 1;
	while (lo < hi) {
		const mid = (lo + hi) >> 1;
		if (points[mid].recorded_at < t) lo = mid + 1;
		else hi = mid;
	}
	if (lo > 0 && t - points[lo - 1].recorded_at < points[lo].recorded_at - t) return lo - 1;
	return lo;
}
