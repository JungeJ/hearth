import { describe, expect, it } from 'vitest';
import type { FeedEntry } from '../api/types';
import {
	byNewest,
	canLoadMore,
	dayLabel,
	emptyFilterCopy,
	filterCounts,
	filterEntries,
	FILTERS,
	groupByDay,
	kindBadge,
	kindLabel,
	mergeEntries,
	nextLimit,
	rowTime,
	unreadIds
} from './logic';

const T0 = Date.UTC(2026, 10, 13, 12, 0, 0) / 1000; // Fri 13 Nov 2026 12:00 UTC
const e = (id: number, kind: FeedEntry['kind'], created_at: number): FeedEntry => ({
	id,
	kind,
	created_at,
	message: `m${id}`
});

describe('filters', () => {
	const all = [
		e(1, 'place_enter', T0),
		e(2, 'place_exit', T0 - 1),
		e(3, 'battery_low', T0 - 2),
		e(4, 'ping_request', T0 - 3),
		e(5, 'ping_fulfilled', T0 - 4),
		e(6, 'join', T0 - 5),
		e(7, 'leave', T0 - 6),
		e(8, 'share_paused', T0 - 7),
		e(9, 'share_resumed', T0 - 8)
	];
	it('maps every API kind into exactly one non-All chip', () => {
		const kinds = all.map((x) => x.kind);
		for (const k of kinds) {
			const hits = FILTERS.filter((f) => f.id !== 'all' && f.kinds?.includes(k));
			expect(hits.length, k).toBe(1);
		}
	});
	it('filters', () => {
		expect(filterEntries(all, 'all')).toHaveLength(9);
		expect(filterEntries(all, 'places').map((x) => x.id)).toEqual([1, 2]);
		expect(filterEntries(all, 'battery').map((x) => x.id)).toEqual([3]);
		expect(filterEntries(all, 'pings').map((x) => x.id)).toEqual([4, 5]);
		expect(filterEntries(all, 'family').map((x) => x.id)).toEqual([6, 7, 8, 9]);
	});
	it('counts', () => {
		expect(filterCounts(all)).toEqual({ all: 9, places: 2, battery: 1, pings: 2, family: 4 });
	});
	it('empty copy', () => {
		expect(emptyFilterCopy('all')).toMatch(/Arrivals, departures/);
		expect(emptyFilterCopy('battery')).toBe('Nothing under “Battery” yet.');
	});
});

describe('kindBadge', () => {
	it('gives each kind a badge and tone', () => {
		expect(kindBadge('place_enter')).toEqual({ icon: 'pin', tone: 'ok' });
		expect(kindBadge('battery_low').tone).toBe('err');
		expect(kindBadge('share_paused').tone).toBe('paused');
		expect(kindBadge('ping_fulfilled').tone).toBe('accent');
		expect(kindBadge('nonsense' as FeedEntry['kind']).icon).toBe('info');
	});
});

describe('kindLabel', () => {
	it('labels every kind', () => {
		expect(kindLabel('place_enter')).toBe('Arrival');
		expect(kindLabel('place_exit')).toBe('Departure');
		expect(kindLabel('share_resumed')).toBe('Sharing resumed');
		expect(kindLabel('x' as FeedEntry['kind'])).toBe('Update');
	});
});

describe('merge and unread', () => {
	it('merges by id, newest first, later list wins', () => {
		const a = [e(1, 'join', 100), e(2, 'join', 200)];
		const b = [{ ...e(2, 'leave', 200) }, e(3, 'join', 300)];
		const m = mergeEntries(a, b);
		expect(m.map((x) => x.id)).toEqual([3, 2, 1]);
		expect(m[1].kind).toBe('leave');
	});
	it('sorts ties by id', () => {
		expect([e(1, 'join', 5), e(2, 'join', 5)].sort(byNewest).map((x) => x.id)).toEqual([2, 1]);
	});
	it('marks the newest N entries as unread', () => {
		const list = [e(1, 'join', 100), e(3, 'join', 300), e(2, 'join', 200)];
		expect([...unreadIds(list, 2)].sort()).toEqual([2, 3]);
		expect(unreadIds(list, 0).size).toBe(0);
		expect(unreadIds(list, -4).size).toBe(0);
		expect(unreadIds(list, 99).size).toBe(3);
	});
});

describe('paging', () => {
	it('grows the window to the cap', () => {
		expect(nextLimit(50)).toBe(100);
		expect(nextLimit(180)).toBe(200);
		expect(nextLimit(200)).toBe(200);
	});
	it('offers more only when a full page came back below the cap', () => {
		expect(canLoadMore(50, 50)).toBe(true);
		expect(canLoadMore(49, 50)).toBe(false);
		expect(canLoadMore(200, 200)).toBe(false);
	});
});

describe('groupByDay', () => {
	const tz = 'Europe/Amsterdam';
	it('labels today, yesterday and older days in the zone', () => {
		const entries = [
			e(5, 'join', T0 - 60),
			e(4, 'join', T0 - 3 * 3600),
			e(3, 'join', T0 - 20 * 3600), // Thu 16:00 CET
			e(2, 'join', T0 - 3 * 86400),
			e(1, 'join', T0 - 3 * 86400 - 600)
		];
		const g = groupByDay(entries, T0, tz, 'en-US');
		expect(g.map((x) => x.label)).toEqual(['TODAY', 'YESTERDAY', 'TUE, NOV 10']);
		expect(g.map((x) => x.entries.length)).toEqual([2, 1, 2]);
	});
	it('uses the viewer zone for the day boundary', () => {
		// 23:30 UTC on Nov 12 is already Nov 13 in Amsterdam, still Nov 12 in New York.
		const at = Date.UTC(2026, 10, 12, 23, 30) / 1000;
		const now = Date.UTC(2026, 10, 13, 8, 0) / 1000;
		expect(groupByDay([e(1, 'join', at)], now, 'Europe/Amsterdam', 'en-US')[0].label).toBe('TODAY');
		expect(groupByDay([e(1, 'join', at)], now, 'America/New_York', 'en-US')[0].label).toBe(
			'YESTERDAY'
		);
	});
	it('handles empty input and unsorted input', () => {
		expect(groupByDay([], T0, tz)).toEqual([]);
		const g = groupByDay([e(1, 'join', T0 - 100), e(2, 'join', T0 - 10)], T0, tz, 'en-US');
		expect(g[0].entries.map((x) => x.id)).toEqual([2, 1]);
	});
	it('formats the weekday label in a locale', () => {
		expect(dayLabel('2026-11-12', 'UTC', 'en-US')).toBe('THU, NOV 12');
		expect(dayLabel('2026-11-12', 'Europe/Amsterdam', 'en-US')).toBe('THU, NOV 12');
	});
});

describe('rowTime', () => {
	it('is relative for recent entries and a clock after six hours', () => {
		expect(rowTime(T0 - 240, T0, 'UTC')).toBe('4 min ago');
		expect(rowTime(T0 - 5, T0, 'UTC')).toBe('just now');
		expect(rowTime(T0 - 5 * 3600, T0, 'UTC')).toBe('5 h ago');
		expect(rowTime(T0 - 8 * 3600, T0, 'UTC')).toBe('04:00');
	});
});
