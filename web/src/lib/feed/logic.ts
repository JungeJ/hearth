// Pure logic for the Activity feed: filters, day grouping,
// unread cursor, merge of live entries. No DOM, no network — unit-tested in logic.spec.ts.
import type { FeedEntry } from '../api/types';
import { formatAgo, formatClock, isoDate } from '../format/age';
import { dayBounds } from '../format/tz';
import type { IconName } from '../ui/icons';

export type FeedKind = FeedEntry['kind'];

export type FilterId = 'all' | 'places' | 'battery' | 'pings' | 'family';

export const FILTERS: { id: FilterId; label: string; kinds: readonly FeedKind[] | null }[] = [
	{ id: 'all', label: 'All', kinds: null },
	{ id: 'places', label: 'Arrivals & Departures', kinds: ['place_enter', 'place_exit'] },
	{ id: 'battery', label: 'Battery', kinds: ['battery_low'] },
	{ id: 'pings', label: 'Pings', kinds: ['ping_request', 'ping_fulfilled'] },
	{ id: 'family', label: 'Family', kinds: ['join', 'leave', 'share_paused', 'share_resumed'] }
];

export function filterEntries(entries: FeedEntry[], filter: FilterId): FeedEntry[] {
	const kinds = FILTERS.find((f) => f.id === filter)?.kinds;
	return kinds ? entries.filter((e) => kinds.includes(e.kind)) : entries;
}

/** Entries per filter, so a chip with nothing behind it can read as empty. */
export function filterCounts(entries: FeedEntry[]): Record<FilterId, number> {
	const out = {} as Record<FilterId, number>;
	for (const f of FILTERS) out[f.id] = filterEntries(entries, f.id).length;
	return out;
}

export type Tone = 'ok' | 'err' | 'accent' | 'paused' | 'muted';

/** Badge glyph + colour family for each event kind. */
export function kindBadge(kind: FeedKind): { icon: IconName; tone: Tone } {
	switch (kind) {
		case 'place_enter':
			return { icon: 'pin', tone: 'ok' };
		case 'place_exit':
			return { icon: 'forward', tone: 'muted' };
		case 'battery_low':
			return { icon: 'bolt', tone: 'err' };
		case 'ping_request':
			return { icon: 'ping', tone: 'accent' };
		case 'ping_fulfilled':
			return { icon: 'check', tone: 'accent' };
		case 'join':
			return { icon: 'user-plus', tone: 'ok' };
		case 'leave':
			return { icon: 'logout', tone: 'muted' };
		case 'share_paused':
			return { icon: 'pause', tone: 'paused' };
		case 'share_resumed':
			return { icon: 'play', tone: 'ok' };
		case 'owner_changed':
			return { icon: 'info', tone: 'muted' };
		default:
			return { icon: 'info', tone: 'muted' };
	}
}

/** Short noun for the sub-line under a row ("Arrival · 08:12"). */
export const KIND_LABEL: Record<FeedKind, string> = {
	place_enter: 'Arrival',
	place_exit: 'Departure',
	battery_low: 'Low battery',
	ping_request: 'Ping sent',
	ping_fulfilled: 'Ping answered',
	join: 'Joined',
	leave: 'Left',
	share_paused: 'Sharing paused',
	share_resumed: 'Sharing resumed',
	owner_changed: 'Owner changed'
};
export const kindLabel = (k: FeedKind): string => KIND_LABEL[k] ?? 'Update';

/** Newest first; ties (same second) by id descending. */
export const byNewest = (a: FeedEntry, b: FeedEntry) => b.created_at - a.created_at || b.id - a.id;

/** Union by id (later arrays win), newest first. */
export function mergeEntries(...lists: FeedEntry[][]): FeedEntry[] {
	const byId = new Map<number, FeedEntry>();
	for (const l of lists) for (const e of l) byId.set(e.id, e);
	return [...byId.values()].sort(byNewest);
}

/**
 * Ids of entries newer than the previous read cursor. The API reports the number of entries since
 * the cursor (`unread_count`) and lists newest first, so the unread ones are the first N.
 */
export function unreadIds(entries: FeedEntry[], unreadCount: number): Set<number> {
	const sorted = [...entries].sort(byNewest);
	return new Set(sorted.slice(0, Math.max(0, unreadCount)).map((e) => e.id));
}

/** The API has no older-than cursor: "load more" asks for a bigger window, up to the cap. */
export const PAGE_SIZE = 50;
export const MAX_LIMIT = 200;
export const nextLimit = (limit: number) => Math.min(MAX_LIMIT, limit + PAGE_SIZE);
export const canLoadMore = (returned: number, limit: number) =>
	returned >= limit && limit < MAX_LIMIT;

export type DayGroup = { key: string; label: string; entries: FeedEntry[] };

/** "THU, NOV 12" in the user's locale and zone. */
export function dayLabel(isoDay: string, timeZone?: string, locale?: string): string {
	const [start] = dayBounds(isoDay, timeZone);
	return new Intl.DateTimeFormat(locale, {
		weekday: 'short',
		month: 'short',
		day: 'numeric',
		timeZone
	})
		.format(new Date((start + 3600) * 1000))
		.toLocaleUpperCase(locale);
}

/** Group newest-first entries by local calendar day: TODAY, YESTERDAY, then weekday + date. */
export function groupByDay(
	entries: FeedEntry[],
	nowSec: number,
	timeZone?: string,
	locale?: string
): DayGroup[] {
	const today = isoDate(nowSec, timeZone);
	const yesterday = isoDate(dayBounds(today, timeZone)[0] - 1, timeZone);
	const groups: DayGroup[] = [];
	for (const e of [...entries].sort(byNewest)) {
		const key = isoDate(e.created_at, timeZone);
		let g = groups[groups.length - 1];
		if (!g || g.key !== key) {
			const label =
				key === today ? 'TODAY' : key === yesterday ? 'YESTERDAY' : dayLabel(key, timeZone, locale);
			g = { key, label, entries: [] };
			groups.push(g);
		}
		g.entries.push(e);
	}
	return groups;
}

/** Row time: relative for the last few hours ("4 min ago"), wall-clock afterwards ("19:40"). */
export function rowTime(createdAt: number, nowSec: number, timeZone?: string): string {
	const age = nowSec - createdAt;
	return age < 6 * 3600 ? formatAgo(age) : formatClock(createdAt, timeZone);
}

export const EMPTY_TITLE = 'Quiet around the hearth';
export const EMPTY_COPY =
	'Arrivals, departures, pings, and low-battery alerts will appear here as your family moves through the day.';

export function emptyFilterCopy(filter: FilterId): string {
	const f = FILTERS.find((x) => x.id === filter);
	return filter === 'all' ? EMPTY_COPY : `Nothing under “${f?.label}” yet.`;
}
