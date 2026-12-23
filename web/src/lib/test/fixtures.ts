// Shared test fixtures (not shipped: only imported from *.spec.ts).
import type { Member } from '../api/types';

export const NOW = 1_781_000_000; // fixed "server now" for deterministic copy

export function member(
	over: Partial<Member> = {},
	loc: Partial<NonNullable<Member['last_location']>> | null = {}
): Member {
	const base: Member = {
		user: {
			id: 'u-alice',
			username: 'alice',
			display_name: 'Alice Van Der Berg',
			avatar_color: '#4A6CF7',
			tz: 'Europe/Amsterdam',
			is_admin: false,
			created_at: NOW - 86400
		} as Member['user'],
		role: 'member',
		sharing_paused: false,
		state: 'stationary',
		last_seen_at: NOW - 120,
		battery_charging: false,
		last_location:
			loc === null
				? null
				: {
						lat: 52.37,
						lon: 4.89,
						accuracy_m: 9,
						recorded_at: NOW - 120,
						source: 'owntracks',
						...loc
					}
	};
	return { ...base, ...over };
}
