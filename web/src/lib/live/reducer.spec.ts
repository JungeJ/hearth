import { describe, expect, it } from 'vitest';
import type { FeedEntry, Place } from '../api/types';
import { member, NOW } from '../test/fixtures';
import { emptyFamilyState, orderedMembers, reduce } from './reducer';

const alice = member();
const bob = member({
	user: { ...alice.user, id: 'u-bob', display_name: 'Bob', username: 'bob' }
});
const home = { id: 'p1', name: 'Home', lat: 52.37, lon: 4.88, radius_m: 150 } as Place;

const snap = () =>
	reduce(
		emptyFamilyState(),
		{ type: 'snapshot', members: [alice, bob], places: [home], server_time: NOW + 3 },
		NOW
	);

describe('reduce', () => {
	it('snapshot replaces members, keeps order, measures clock offset', () => {
		const s = snap();
		expect(s.order).toEqual(['u-alice', 'u-bob']);
		expect(s.members['u-bob'].user.display_name).toBe('Bob');
		expect(s.places).toEqual([home]);
		expect(s.clockOffset).toBe(3);
		expect(s.updatedAt).toBe(NOW);
		// A snapshot without server_time keeps the previous offset.
		const s2 = reduce(s, { type: 'snapshot', members: [bob], places: [], server_time: 0 }, NOW + 9);
		expect(s2.clockOffset).toBe(3);
		expect(s2.order).toEqual(['u-bob']);
	});

	it('member_update upserts and appends new members', () => {
		const s = snap();
		const moved = member({ state: 'moving' }, { recorded_at: NOW + 10, lat: 52.4 });
		const s2 = reduce(s, { type: 'member_update', member: moved }, NOW + 11);
		expect(s2.members['u-alice'].last_location?.lat).toBe(52.4);
		expect(s2.order).toEqual(['u-alice', 'u-bob']);
		expect(s2.updatedAt).toBe(NOW + 11);

		const carol = member({ user: { ...alice.user, id: 'u-carol', display_name: 'Carol' } });
		const s3 = reduce(s2, { type: 'member_update', member: carol }, NOW + 12);
		expect(s3.order).toEqual(['u-alice', 'u-bob', 'u-carol']);
	});

	it('ignores out-of-order updates in the same state', () => {
		const s = snap();
		const older = member({}, { recorded_at: NOW - 999 });
		expect(reduce(s, { type: 'member_update', member: older }, NOW)).toBe(s);
		// …but a state change (e.g. paused) applies even with an older fix.
		const paused = member({ state: 'paused', sharing_paused: true }, { recorded_at: NOW - 999 });
		expect(reduce(s, { type: 'member_update', member: paused }, NOW).members['u-alice'].state).toBe(
			'paused'
		);
	});

	it('ignores malformed member updates', () => {
		const s = snap();
		// @ts-expect-error deliberately malformed
		expect(reduce(s, { type: 'member_update', member: {} }, NOW)).toBe(s);
	});

	it('place events are kept newest-first and capped', () => {
		let s = snap();
		for (let i = 0; i < 25; i++) {
			s = reduce(
				s,
				{
					type: 'place_event',
					member_id: 'u-alice',
					place_id: 'p1',
					kind: 'enter',
					occurred_at: i
				},
				NOW
			);
		}
		expect(s.recentEvents).toHaveLength(20);
		expect(s.recentEvents[0].occurred_at).toBe(24);
	});

	it('notifications bump the unread count', () => {
		const n = { id: 'n1', kind: 'arrival', created_at: NOW } as unknown as FeedEntry;
		const s = reduce(snap(), { type: 'notification', notification: n }, NOW);
		expect(s.unread).toBe(1);
		expect(s.notifications[0]).toBe(n);
		// @ts-expect-error deliberately malformed
		expect(reduce(s, { type: 'notification' }, NOW)).toBe(s);
	});

	it('member_removed drops the member and their recent events', () => {
		let s = snap();
		s = reduce(
			s,
			{ type: 'place_event', member_id: 'u-bob', place_id: 'p1', kind: 'enter', occurred_at: 1 },
			NOW
		);
		const out = reduce(s, { type: 'member_removed', family_id: 'f1', user_id: 'u-bob' }, NOW);
		expect(out.order).toEqual(['u-alice']);
		expect(out.members['u-bob']).toBeUndefined();
		expect(out.recentEvents).toEqual([]);
		// unknown member: no change
		expect(reduce(out, { type: 'member_removed', family_id: 'f1', user_id: 'u-bob' }, NOW)).toBe(
			out
		);
	});

	it('keeps a paused member without last_location', () => {
		const paused = { ...bob, sharing_paused: true, last_location: undefined } as typeof bob;
		const s = reduce(snap(), { type: 'member_update', member: paused }, NOW + 1);
		expect(s.members['u-bob'].last_location).toBeUndefined();
		expect(orderedMembers(s, 'u-alice')).toHaveLength(2);
	});

	it('ping and unknown messages are no-ops', () => {
		const s = snap();
		expect(reduce(s, { type: 'ping', t: 1 }, NOW)).toBe(s);
		// @ts-expect-error unknown type
		expect(reduce(s, { type: 'mystery' }, NOW)).toBe(s);
	});
});

describe('orderedMembers', () => {
	it('puts self first', () => {
		const s = snap();
		expect(orderedMembers(s, 'u-bob').map((m) => m.user.id)).toEqual(['u-bob', 'u-alice']);
		expect(orderedMembers(s, null).map((m) => m.user.id)).toEqual(['u-alice', 'u-bob']);
	});
});
