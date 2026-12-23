// Freshness + battery copy for chips, cards and markers.
import type { Member } from '../api/types';
import { formatAge, formatAgo, formatSince } from './age';

export type FreshState = 'moving' | 'stationary' | 'stale' | 'offline' | 'paused' | 'web';
export type FreshIcon =
	| 'walk'
	| 'home'
	| 'school'
	| 'work'
	| 'gym'
	| 'shop'
	| 'star'
	| 'pin'
	| 'check'
	| 'clock'
	| 'cloud-off'
	| 'pause'
	| 'globe'
	| 'question';

export type Freshness = {
	state: FreshState;
	label: string;
	icon: FreshIcon;
	/** Age of the last observation in seconds (null when the member never shared). */
	ageSec: number | null;
};

/** A moving member whose last fix is older than this is shown as "updated … ago". */
export const MOVING_MAX_AGE_S = 10 * 60;

const PLACE_ICONS = new Set(['home', 'school', 'work', 'gym', 'shop', 'star', 'pin']);

function placeIcon(icon: string | undefined): FreshIcon {
	return icon && PLACE_ICONS.has(icon) ? (icon as FreshIcon) : 'pin';
}

/**
 * Derive the chip for a member at client time nowSec (server-aligned seconds). The server state is
 * authoritative; the client only re-renders ages and demotes a "moving" fix that has gone quiet.
 */
export function freshness(m: Member, nowSec: number, timeZone?: string): Freshness {
	const loc = m.last_location ?? null;
	const seenAt = loc?.recorded_at ?? (m.last_seen_at || null);
	const ageSec = seenAt ? Math.max(0, nowSec - seenAt) : null;

	if (m.sharing_paused || m.state === 'paused') {
		return { state: 'paused', label: 'sharing paused', icon: 'pause', ageSec };
	}
	if (!loc) {
		return { state: 'offline', label: 'no location shared yet', icon: 'question', ageSec };
	}
	if (m.state === 'offline') {
		const lastSeen = m.last_seen_at ? Math.max(0, nowSec - m.last_seen_at) : ageSec;
		return {
			state: 'offline',
			label: lastSeen != null ? `offline · last seen ${formatAgo(lastSeen)}` : 'offline',
			icon: 'cloud-off',
			ageSec
		};
	}
	if (m.state === 'stale') {
		return { state: 'stale', label: `stale — ${formatAge(ageSec ?? 0)}`, icon: 'clock', ageSec };
	}
	if (m.state === 'moving' && (ageSec ?? 0) <= MOVING_MAX_AGE_S) {
		if (loc.source === 'web') {
			return { state: 'web', label: 'live via web (while open)', icon: 'globe', ageSec };
		}
		return {
			state: 'moving',
			label: `live (moving) · ${formatAgo(ageSec ?? 0)}`,
			icon: 'walk',
			ageSec
		};
	}
	if (m.current_place) {
		const since = m.stationary_since ?? seenAt ?? nowSec;
		return {
			state: 'stationary',
			label: `at ${m.current_place.name} since ${formatSince(since, nowSec, timeZone)}`,
			icon: placeIcon(m.current_place.icon),
			ageSec
		};
	}
	return {
		state: 'stationary',
		label: `updated ${formatAgo(ageSec ?? 0)}`,
		icon: 'check',
		ageSec
	};
}

export type BatteryInfo = {
	kind: 'normal' | 'charging' | 'low' | 'unknown';
	label: string;
	aria: string;
	/** 0–4 bars for the icon. */
	bars: number;
};

/** BatteryPill model; low = ≤ the family alert threshold and discharging. */
export function battery(
	pct: number | null | undefined,
	charging: boolean,
	alertPct = 15
): BatteryInfo {
	if (pct == null) return { kind: 'unknown', label: '—%', aria: 'Battery unknown', bars: 0 };
	const p = Math.max(0, Math.min(100, Math.round(pct)));
	const bars = p >= 88 ? 4 : p >= 60 ? 3 : p >= 35 ? 2 : p > alertPct ? 1 : 0;
	if (charging) return { kind: 'charging', label: `${p}%`, aria: `Battery ${p}%, charging`, bars };
	if (p <= alertPct) return { kind: 'low', label: `${p}% — low`, aria: `Battery ${p}%, low`, bars };
	return { kind: 'normal', label: `${p}%`, aria: `Battery ${p}%`, bars };
}

/** Two-letter initials for the avatar fallback. */
export function initials(name: string): string {
	const parts = name.trim().split(/\s+/).filter(Boolean);
	if (parts.length === 0) return '?';
	if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
	return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

/** First name for compact UI ("Alice Van Der Berg" → "Alice"). */
export function firstName(name: string): string {
	return name.trim().split(/\s+/)[0] || name;
}
