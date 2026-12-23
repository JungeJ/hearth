// Pure logic for Settings → Phones → Tracking: presets, Advanced fields,
// validation and status copy. No DOM, no network — unit-tested in logic.spec.ts.
import type { components } from '../api/schema';
import { formatClock } from '../format/age';

export type TrackingSettings = components['schemas']['OwnTracksSettings'];
export type TrackingUpdate = components['schemas']['OwnTracksSettingsUpdate'];
export type Preset = TrackingSettings['preset'];
export type Values = Record<string, number>;

export const LIVE_HOURS = [1, 2, 4, 8] as const;

export type PresetInfo = {
	id: Exclude<Preset, 'custom'>;
	title: string;
	summary: string;
	note: string;
};

/** Honest one-line battery notes — the numbers mirror the server's presets. */
export const PRESETS: PresetInfo[] = [
	{
		id: 'battery',
		title: 'Battery saver',
		summary: 'Every 500 m or 15 min',
		note: 'Lowest battery use. Updates can be a few minutes late.'
	},
	{
		id: 'balanced',
		title: 'Balanced',
		summary: 'Every 200 m or 5 min',
		note: 'The default. Light on battery for most days.'
	},
	{
		id: 'precise',
		title: 'Precise',
		summary: 'Every 100 m or 2 min',
		note: 'More frequent updates; uses noticeably more battery.'
	}
];

export type Field = {
	key: string;
	label: string;
	unit: string;
	hint: string;
	/** Only meaningful on this platform (the server sends it to both). */
	only?: 'ios' | 'android';
};

export const FIELDS: Field[] = [
	{
		key: 'monitoring',
		label: 'Mode',
		unit: '',
		hint: '1 = significant changes (saves battery), 2 = move (continuous, uses a lot)'
	},
	{
		key: 'locatorDisplacement',
		label: 'Minimum distance',
		unit: 'm',
		hint: 'Report after moving this far',
		only: 'android'
	},
	{
		key: 'locatorInterval',
		label: 'Minimum interval',
		unit: 's',
		hint: 'Wait at least this long between reports',
		only: 'android'
	},
	{
		key: 'moveModeLocatorInterval',
		label: 'Move-mode interval',
		unit: 's',
		hint: 'How often to report in Move mode'
	},
	{
		key: 'ping',
		label: 'Heartbeat',
		unit: 'min',
		hint: 'Check in even when standing still',
		only: 'android'
	},
	{
		key: 'ignoreInaccurateLocations',
		label: 'Ignore if less accurate than',
		unit: 'm',
		hint: 'Hearth ignores less accurate fixes (they stay in your data export); 0 keeps every fix'
	},
	{
		key: 'downgrade',
		label: 'Leave Move mode at battery',
		unit: '%',
		hint: '0 = never',
		only: 'ios'
	},
	{
		key: 'adapt',
		label: 'Leave Move mode after standing still',
		unit: 'min',
		hint: '0 = never',
		only: 'ios'
	}
];

/** Fields to show for a platform (platform-specific ones are marked, none are hidden). */
export function fieldNote(f: Field, platform: 'ios' | 'android'): string | null {
	if (!f.only || f.only === platform) return null;
	return f.only === 'ios' ? 'Used by iPhones only' : 'Used by Android only';
}

/** Validate one field against the server's limits; null when fine. */
export function validateField(
	key: string,
	raw: string | number,
	limits: TrackingSettings['limits']
): string | null {
	const lim = limits[key];
	if (!lim) return 'Not editable';
	const n = typeof raw === 'number' ? raw : raw.trim() === '' ? NaN : Number(raw);
	if (!Number.isFinite(n) || !Number.isInteger(n)) return 'Enter a whole number';
	if (n < lim.min || n > lim.max) return `Between ${lim.min} and ${lim.max}`;
	return null;
}

/** All errors for a draft (strings as typed), keyed by field. Empty when valid. */
export function draftErrors(
	draft: Record<string, string>,
	limits: TrackingSettings['limits']
): Record<string, string> {
	const out: Record<string, string> = {};
	for (const f of FIELDS) {
		const e = validateField(f.key, draft[f.key] ?? '', limits);
		if (e) out[f.key] = e;
	}
	return out;
}

export function toDraft(v: Values): Record<string, string> {
	return Object.fromEntries(FIELDS.map((f) => [f.key, String(v[f.key] ?? '')]));
}

/** Request body for the Advanced section. */
export function customBody(draft: Record<string, string>): TrackingUpdate {
	return {
		preset: 'custom',
		settings: Object.fromEntries(FIELDS.map((f) => [f.key, Number(draft[f.key])]))
	};
}

export function presetBody(id: Preset, liveHours?: 1 | 2 | 4 | 8): TrackingUpdate {
	return id === 'live' ? { preset: 'live', live_hours: liveHours ?? 1 } : { preset: id };
}

export function presetTitle(id: Preset): string {
	if (id === 'live') return 'Live';
	if (id === 'custom') return 'Custom';
	return PRESETS.find((p) => p.id === id)?.title ?? id;
}

/** Status line under the presets. */
export function statusLine(s: TrackingSettings['status'], tz?: string): string {
	if (s.state === 'active' && s.active_since)
		return `Active since ${formatClock(s.active_since, tz)}`;
	if (s.state === 'active') return 'In use on your phone';
	if (s.state === 'sent' && s.sent_at) return `Sent ${formatClock(s.sent_at, tz)}`;
	if (s.state === 'sent') return 'Sent';
	return 'Waiting for phone…';
}

/** Longer explanation of the status for the small print. */
export function statusHint(s: TrackingSettings['status']): string {
	if (s.state === 'pending')
		return 'Your phone picks the change up the next time it checks in with Hearth.';
	if (s.state === 'sent') return 'Delivered. It applies as soon as OwnTracks processes it.';
	if (!s.active_since) return 'Using the settings from when you connected it.';
	if (!s.active_since) return 'Using the settings from when you connected it.';
	return 'The phone has checked in since the change.';
}

/** "1 h 20 min left" until live_until; null when not live or already over. */
export function liveLeft(liveUntil: number | null | undefined, nowSec: number): string | null {
	if (!liveUntil || liveUntil <= nowSec) return null;
	const mins = Math.ceil((liveUntil - nowSec) / 60);
	const h = Math.floor(mins / 60);
	const m = mins % 60;
	if (h && m) return `${h} h ${m} min left`;
	return h ? `${h} h left` : `${m} min left`;
}

export function liveLabel(h: number): string {
	return `${h} h`;
}

/** The honest per-platform note (same screen on both). */
export function platformNote(platform: 'ios' | 'android'): string {
	return platform === 'android'
		? 'Android follows these numbers directly: distance, interval and heartbeat.'
		: 'On an iPhone in normal mode Apple decides when to report (roughly every 500 m or 5 minutes), so the distance and interval settings change little. Live is what makes the biggest difference.';
}

export const BATTERY_NOTE = 'Live uses a lot of battery and switches back to Balanced by itself.';

/** The draft differs from the values the phone has. */
export function draftChanged(draft: Record<string, string>, v: Values): boolean {
	return FIELDS.some((f) => draft[f.key] !== String(v[f.key]));
}
