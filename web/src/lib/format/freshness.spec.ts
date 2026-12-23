import { describe, expect, it } from 'vitest';
import { member, NOW } from '../test/fixtures';
import { MOVING_MAX_AGE_S, battery, firstName, freshness, initials } from './freshness';

const TZ = 'UTC';

describe('freshness copy', () => {
	it('paused wins over everything', () => {
		const f = freshness(member({ sharing_paused: true, state: 'moving' }), NOW, TZ);
		expect(f).toMatchObject({ state: 'paused', label: 'sharing paused', icon: 'pause' });
		expect(freshness(member({ state: 'paused' }), NOW, TZ).state).toBe('paused');
	});
	it('no location yet', () => {
		const f = freshness(member({ last_seen_at: 0 }, null), NOW, TZ);
		expect(f).toMatchObject({
			state: 'offline',
			label: 'no location shared yet',
			icon: 'question'
		});
		expect(f.ageSec).toBeNull();
	});
	it('offline shows last seen', () => {
		const f = freshness(member({ state: 'offline', last_seen_at: NOW - 3 * 3600 }), NOW, TZ);
		expect(f).toMatchObject({ state: 'offline', label: 'offline · last seen 3 h ago' });
		const g = freshness(member({ state: 'offline', last_seen_at: 0 }), NOW, TZ);
		expect(g.label).toBe('offline · last seen 2 min ago');
	});
	it('stale shows the age with an em dash', () => {
		const f = freshness(member({ state: 'stale' }, { recorded_at: NOW - 3 * 3600 - 60 }), NOW, TZ);
		expect(f).toMatchObject({ state: 'stale', label: 'stale — 3 h', icon: 'clock' });
	});
	it('moving reads live with seconds in the first minute', () => {
		const f = freshness(member({ state: 'moving' }, { recorded_at: NOW - 40 }), NOW, TZ);
		expect(f).toMatchObject({ state: 'moving', label: 'live (moving) · 40 s ago', icon: 'walk' });
		expect(f.ageSec).toBe(40);
	});
	it('moving from the web source says "while open"', () => {
		const f = freshness(
			member({ state: 'moving' }, { recorded_at: NOW - 5, source: 'web' }),
			NOW,
			TZ
		);
		expect(f).toMatchObject({ state: 'web', label: 'live via web (while open)', icon: 'globe' });
	});
	it('a quiet "moving" fix is demoted to "updated … ago"', () => {
		const f = freshness(
			member({ state: 'moving' }, { recorded_at: NOW - MOVING_MAX_AGE_S - 60 }),
			NOW,
			TZ
		);
		expect(f).toMatchObject({ state: 'stationary', label: 'updated 11 min ago', icon: 'check' });
	});
	it('at a place since a clock time', () => {
		const since = Date.UTC(2026, 5, 15, 13, 42) / 1000;
		const f = freshness(
			member({
				current_place: { id: 'p1', name: 'School', icon: 'school' },
				stationary_since: since
			}),
			since + 3600,
			TZ
		);
		expect(f).toMatchObject({
			state: 'stationary',
			label: 'at School since 13:42',
			icon: 'school'
		});
	});
	it('unknown place icons fall back to a pin', () => {
		const f = freshness(
			member({
				current_place: { id: 'p', name: 'Club', icon: 'rocket' },
				stationary_since: NOW - 60
			}),
			NOW,
			TZ
		);
		expect(f.icon).toBe('pin');
		const g = freshness(member({ current_place: { id: 'p', name: 'Club' } }), NOW, TZ);
		expect(g.icon).toBe('pin');
	});
	it('stationary without a place says updated', () => {
		expect(freshness(member(), NOW, TZ).label).toBe('updated 2 min ago');
	});
	it('clock skew never yields negative ages', () => {
		expect(freshness(member({}, { recorded_at: NOW + 30 }), NOW, TZ).ageSec).toBe(0);
	});
});

describe('battery', () => {
	it.each([
		[null, false, 'unknown', '—%', 0],
		[100, false, 'normal', '100%', 4],
		[87, true, 'charging', '87%', 3],
		[40, false, 'normal', '40%', 2],
		[20, false, 'normal', '20%', 1],
		[12, false, 'low', '12% — low', 0],
		[12, true, 'charging', '12%', 0],
		[140, false, 'normal', '100%', 4]
	] as const)('%s%% charging=%s → %s', (pct, ch, kind, label, bars) => {
		const b = battery(pct, ch);
		expect(b.kind).toBe(kind);
		expect(b.label).toBe(label);
		expect(b.bars).toBe(bars);
		expect(b.aria).toMatch(/^Battery/);
	});
	it('honours a custom alert threshold', () => {
		expect(battery(25, false, 30).kind).toBe('low');
	});
});

describe('names', () => {
	it('initials', () => {
		expect(initials('Alice Van Der Berg')).toBe('AB');
		expect(initials('  bram ')).toBe('BR');
		expect(initials('')).toBe('?');
	});
	it('firstName', () => {
		expect(firstName('Alice Van Der Berg')).toBe('Alice');
		expect(firstName('   ')).toBe('   ');
	});
});
