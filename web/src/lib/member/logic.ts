// Pure logic for the member-detail screen: timeline
// rows, scrubber mapping, replay clock, trail split, copy for empty days. No DOM, no network.
import type { LocationPoint, TimelineBlock } from '../api/types';
import { pathDistance } from '../app/day';
import { formatDuration } from '../format/age';

/** Within this many seconds of the previous fix the scrub marker is interpolated (active trip). */
export const INTERPOLATE_MAX_S = 300;
/** A gap between two fixes at least this long is shown as "no updates" in the timeline. */
export const GAP_MIN_S = 2 * 3600;
/** Replay length at 1× and 2×. */
export const REPLAY_MS = { 1: 8000, 2: 4000 } as const;
export type Speed = keyof typeof REPLAY_MS;
/** Reduced motion: replay steps from visit to visit at this cadence. */
export const STEP_MS = 1000;

export type Scrub = { lat: number; lon: number; idx: number; interpolated: boolean };

/** Index of the last point with recorded_at <= t, or -1 when t precedes all points. */
export function lastIndexAtOrBefore(points: LocationPoint[], t: number): number {
	let lo = 0;
	let hi = points.length;
	while (lo < hi) {
		const mid = (lo + hi) >> 1;
		if (points[mid].recorded_at <= t) lo = mid + 1;
		else hi = mid;
	}
	return lo - 1;
}

/**
 * Where the hollow scrub marker sits at time t: linearly interpolated between the bounding points
 * while t is within INTERPOLATE_MAX_S of the previous fix (a trip), otherwise snapped to the nearest.
 */
export function scrubPosition(points: LocationPoint[], t: number): Scrub | null {
	if (points.length === 0) return null;
	const i = lastIndexAtOrBefore(points, t);
	if (i < 0) return { lat: points[0].lat, lon: points[0].lon, idx: 0, interpolated: false };
	const a = points[i];
	const b = points[i + 1];
	if (!b) return { lat: a.lat, lon: a.lon, idx: i, interpolated: false };
	if (t - a.recorded_at <= INTERPOLATE_MAX_S && b.recorded_at > a.recorded_at) {
		const k = (t - a.recorded_at) / (b.recorded_at - a.recorded_at);
		return {
			lat: a.lat + (b.lat - a.lat) * k,
			lon: a.lon + (b.lon - a.lon) * k,
			idx: i,
			interpolated: true
		};
	}
	const nearest = t - a.recorded_at <= b.recorded_at - t ? i : i + 1;
	return { lat: points[nearest].lat, lon: points[nearest].lon, idx: nearest, interpolated: false };
}

/** Index of the timeline block containing t, or -1. */
export function blockIndexAt(blocks: TimelineBlock[], t: number): number {
	return blocks.findIndex((b) => t >= b.from && t < b.to);
}

// ------------------------------------------------------------------ trail split
/** Points drawn at full strength (<= cursor) and the dimmed dashed "future" preview. */
export function splitTrail(
	points: LocationPoint[],
	cursor: number | null
): { done: LocationPoint[]; future: LocationPoint[] } {
	if (cursor == null) return { done: points, future: [] };
	const i = lastIndexAtOrBefore(points, cursor);
	// The future line starts at the last drawn point so the two halves join up.
	return {
		done: points.slice(0, i + 1),
		future: i + 1 < points.length ? points.slice(Math.max(i, 0)) : []
	};
}

// ------------------------------------------------------------------ replay clock
/** True when the cursor is close enough to the end that Replay should start from the beginning. */
export function atEnd(cursor: number | null, min: number, max: number): boolean {
	return cursor == null || cursor >= max - Math.max(60, (max - min) * 0.01);
}

/**
 * Plan a replay from the current cursor: restarts at `min` when at the end; otherwise continues,
 * taking the proportional share of the full duration so the playhead speed stays constant.
 */
export function replayPlan(
	cursor: number | null,
	min: number,
	max: number,
	speed: Speed
): { from: number; durationMs: number } {
	const total = REPLAY_MS[speed];
	if (cursor == null || atEnd(cursor, min, max)) return { from: min, durationMs: total };
	const frac = (max - cursor) / Math.max(1, max - min);
	return { from: cursor, durationMs: Math.max(600, total * frac) };
}

/** Cursor time after elapsedMs of a replay plan; done = playhead reached `max`. */
export function replayCursor(
	plan: { from: number; durationMs: number },
	max: number,
	elapsedMs: number
): { cursor: number; done: boolean } {
	const k = Math.min(1, Math.max(0, elapsedMs / plan.durationMs));
	return { cursor: plan.from + (max - plan.from) * k, done: k >= 1 };
}

/** Reduced motion: the instants a stepped replay visits (each visit/trip start, then the end). */
export function replayStops(blocks: TimelineBlock[], min: number, max: number): number[] {
	const stops = new Set<number>([min]);
	for (const b of blocks) if (b.from > min && b.from < max) stops.add(b.from);
	stops.add(max);
	return [...stops].sort((a, b) => a - b);
}

/** The next stop strictly after the cursor, or null when finished. */
export function nextStop(stops: number[], cursor: number | null): number | null {
	if (cursor == null) return stops[0] ?? null;
	return stops.find((s) => s > cursor + 1) ?? null;
}

// ------------------------------------------------------------------ timeline rows
export type Row =
	| { kind: 'stay'; block: TimelineBlock; from: number; to: number; open: boolean }
	| {
			kind: 'trip';
			block: TimelineBlock;
			from: number;
			to: number;
			open: boolean;
			distanceM: number;
	  }
	| { kind: 'gap'; from: number; to: number };

/**
 * Timeline rows for the list under the ribbon: server blocks (stays at places, trips between them
 * with their distance) plus "no updates" gaps of >= GAP_MIN_S that are not simply a stay.
 */
export function timelineRows(
	blocks: TimelineBlock[],
	points: LocationPoint[],
	nowSec: number,
	isToday: boolean
): Row[] {
	const rows: Row[] = blocks.map((block, i) => {
		const open = isToday && i === blocks.length - 1 && block.to >= nowSec - 120;
		if (block.place) return { kind: 'stay', block, from: block.from, to: block.to, open };
		const within = points.filter((p) => p.recorded_at >= block.from && p.recorded_at <= block.to);
		return {
			kind: 'trip',
			block,
			from: block.from,
			to: block.to,
			open,
			distanceM: pathDistance(within)
		};
	});
	for (let i = 1; i < points.length; i++) {
		const a = points[i - 1].recorded_at;
		const b = points[i].recorded_at;
		if (b - a < GAP_MIN_S) continue;
		const insideStay = blocks.some((bl) => bl.place && bl.from <= a && bl.to >= b);
		if (!insideStay) rows.push({ kind: 'gap', from: a, to: b });
	}
	return rows.sort((x, y) => x.from - y.from || (x.kind === 'gap' ? 1 : -1));
}

// ------------------------------------------------------------------ copy
const longDay = (iso: string) =>
	new Intl.DateTimeFormat('en-GB', {
		weekday: 'long',
		day: 'numeric',
		month: 'short',
		timeZone: 'UTC'
	}).format(new Date(`${iso}T12:00:00Z`));

/** Strip label: "Today" for the last day, else "Thu 12". */
export function dayLabel(iso: string, isLast: boolean): string {
	if (isLast) return 'Today';
	return new Intl.DateTimeFormat('en-GB', {
		weekday: 'short',
		day: 'numeric',
		timeZone: 'UTC'
	}).format(new Date(`${iso}T12:00:00Z`));
}

export function emptyDayTitle(iso: string, isToday: boolean): string {
	return isToday
		? 'No location history yet today'
		: `No location history recorded on ${longDay(iso)}`;
}

export const PRUNE_NOTE = 'History older than 30 days is automatically pruned.';

export function gapLabel(from: number, to: number): string {
	return `No updates · ${formatDuration(to - from)}`;
}

/** Walk the day strip one step; clamps at both ends. */
export function stepDay(days: string[], current: string, delta: -1 | 1): string {
	const i = days.indexOf(current);
	if (i < 0) return days[days.length - 1];
	return days[Math.min(days.length - 1, Math.max(0, i + delta))];
}
