// Pure decisions for the Settings screen (no I/O): sharing copy, battery-threshold mapping, history
// ranges, avatar crop maths, validation and the one-line summaries.
import type { components } from '../api/schema';
import { formatAgo } from '../format/age';
import { dayBounds } from '../format/tz';

type DeviceToken = components['schemas']['DeviceToken'];

// ------------------------------------------------------------------ sharing
export const PAUSE_TITLE = 'Pause location sharing?';
export const PAUSE_BODY =
	'Your family will see “sharing paused” on your card and in the activity feed. Nothing new is shown until you resume.';

export function sharingHint(paused: boolean): string {
	return paused
		? 'Paused — your family sees “sharing paused” instead of your location.'
		: 'Your family sees where you are, on the map and in the feed.';
}

// ------------------------------------------------------------------ phones summary
export type PhoneHealth = { tone: 'ok' | 'warn' | 'none'; title: string; detail: string };

/** Seconds without a post before a connected phone counts as quiet (OwnTracks is silent when still). */
export const QUIET_AFTER_S = 24 * 3600;

export function phoneHealth(list: DeviceToken[], nowSec: number): PhoneHealth {
	const active = list.filter((d) => !d.revoked_at);
	if (!active.length) {
		return {
			tone: 'none',
			title: 'No phone connected',
			detail: 'Connect a phone so Hearth can see your location.'
		};
	}
	const posted = active.filter((d) => d.last_used_at);
	const waiting = active.length - posted.length;
	const newest = posted.reduce((m, d) => Math.max(m, d.last_used_at ?? 0), 0);
	const phones = `${active.length} ${active.length === 1 ? 'phone' : 'phones'}`;
	if (!posted.length) {
		return {
			tone: 'warn',
			title: `${phones} connected`,
			detail: 'Waiting for the first location.'
		};
	}
	if (nowSec - newest > QUIET_AFTER_S) {
		return {
			tone: 'warn',
			title: 'Your phone has gone quiet',
			detail: `Last post ${formatAgo(nowSec - newest)}. Open OwnTracks and check it is running.`
		};
	}
	const extra = waiting ? ` · ${waiting} waiting for a first location` : '';
	return {
		tone: waiting ? 'warn' : 'ok',
		title: waiting ? `${phones} connected` : 'All phones healthy',
		detail: `Last post ${formatAgo(nowSec - newest)}${extra}`
	};
}

// ------------------------------------------------------------------ family
export const THRESHOLD_MIN = 10;
export const THRESHOLD_MAX = 30;
export const THRESHOLD_STEP = 5;
export const THRESHOLD_DEFAULT = 15;

export function clampThreshold(v: number): number {
	const n = Math.round(v / THRESHOLD_STEP) * THRESHOLD_STEP;
	return Math.min(THRESHOLD_MAX, Math.max(THRESHOLD_MIN, n));
}

/** Server value (0 = off, else a percentage) → switch + slider position. */
export function thresholdState(pct: number): { on: boolean; value: number } {
	if (!(pct > 0)) return { on: false, value: THRESHOLD_DEFAULT };
	return { on: true, value: clampThreshold(pct) };
}

/** Switch + slider → the value sent to the server. */
export function thresholdToApi(on: boolean, value: number): number {
	return on ? clampThreshold(value) : 0;
}

export function thresholdLabel(pct: number): string {
	return pct > 0 ? `${pct}%` : 'Off';
}

/** Retention choices the server accepts (0 = keep everything). */
export const RETENTION_OPTIONS: { v: number; label: string }[] = [
	{ v: 7, label: '7 days' },
	{ v: 30, label: '30 days' },
	{ v: 90, label: '90 days' },
	{ v: 365, label: '1 year' },
	{ v: 0, label: 'Keep everything' }
];

/** Options for the picker; a value set outside the list (e.g. by an older server) stays selectable. */
export function retentionChoices(current: number): { v: number; label: string }[] {
	if (RETENTION_OPTIONS.some((o) => o.v === current)) return RETENTION_OPTIONS;
	return [{ v: current, label: `${current} days` }, ...RETENTION_OPTIONS];
}

export function retentionPeriod(days: number): string {
	return RETENTION_OPTIONS.find((o) => o.v === days)?.label ?? `${days} days`;
}

export function retentionText(days: number): string {
	if (!(days > 0)) return 'Kept until you delete it';
	return `${retentionPeriod(days)} · older points are removed automatically`;
}

/** True when `next` keeps less history than `current` (0 = everything). */
export function isShortening(current: number, next: number): boolean {
	if (!(next > 0) || next === current) return false;
	return !(current > 0) || next < current;
}

export function shortenTitle(days: number): string {
	return `Shorten history to ${retentionPeriod(days)}?`;
}

export function shortenBody(days: number): string {
	return `Location history older than ${retentionPeriod(days)} will be deleted for everyone in the family. This can’t be undone.`;
}

export const KEEP_EVERYTHING_NOTE =
	'History keeps growing, slowly: a few megabytes per person per year.';

// ------------------------------------------------------------------ profile
export const DISPLAY_NAME_MAX = 60;

export function validateDisplayName(name: string): string | null {
	const n = name.trim();
	if (!n) return 'Enter a name.';
	if (n.length > DISPLAY_NAME_MAX) return `Use at most ${DISPLAY_NAME_MAX} characters.`;
	return null;
}

// ------------------------------------------------------------------ avatar
export const AVATAR_SIZE = 256;
/** The server rejects bigger uploads (413). */
export const AVATAR_MAX_BYTES = 512 * 1024;

/** Largest centred square inside a w×h image. */
export function cropRect(w: number, h: number): { sx: number; sy: number; size: number } {
	const size = Math.max(0, Math.min(w, h));
	return { sx: Math.floor((w - size) / 2), sy: Math.floor((h - size) / 2), size };
}

export function avatarErrorCopy(status: number): string {
	if (status === 413) return 'That photo is too large — try a smaller one.';
	if (status === 400) return 'That file is not a usable picture.';
	if (status === 0) return 'Can’t reach the server — try again.';
	return 'Could not save the photo. Try again.';
}

// ------------------------------------------------------------------ export
export type ExportFormat = 'gpx' | 'json';

export const EXPORT_FORMATS: { v: ExportFormat; label: string }[] = [
	{ v: 'gpx', label: 'GPX track' },
	{ v: 'json', label: 'JSON archive' }
];

export function exportFilename(format: ExportFormat, nowSec: number): string {
	const d = new Date(nowSec * 1000).toISOString().slice(0, 10);
	return `hearth-history-${d}.${format}`;
}

/** Name of the all-my-data download (`GET /me/export`). */
export function myDataFilename(nowSec: number): string {
	return `hearth-my-data-${new Date(nowSec * 1000).toISOString().slice(0, 10)}.json`;
}

// ------------------------------------------------------------------ clear history
export type RangeKind = 'hour' | 'today' | 'week' | 'custom';

// `short` is the button text (fits one row on a 360 px phone); `label` is used in sentences.
export const RANGE_OPTIONS: { v: RangeKind; label: string; short: string }[] = [
	{ v: 'hour', label: 'Last hour', short: '1 hour' },
	{ v: 'today', label: 'Today', short: 'Today' },
	{ v: 'week', label: 'Last 7 days', short: '7 days' },
	{ v: 'custom', label: 'Custom', short: 'Custom' }
];

export type Range = { from: number; to: number };

/** ISO day (YYYY-MM-DD) of an instant in a zone. */
export function isoDay(nowSec: number, tz?: string): string {
	return new Intl.DateTimeFormat('en-CA', {
		timeZone: tz,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit'
	}).format(new Date(nowSec * 1000));
}

const ISO_RE = /^\d{4}-\d{2}-\d{2}$/;

export function customError(from: string, to: string, nowSec: number, tz?: string): string | null {
	if (!ISO_RE.test(from) || !ISO_RE.test(to)) return 'Pick a start and an end day.';
	if (from > to) return 'The start day must not be after the end day.';
	if (from > isoDay(nowSec, tz)) return 'That range is in the future.';
	return null;
}

/**
 * [from, to] Unix seconds for a preset. Custom uses whole calendar days in `tz` (inclusive of the
 * last day, capped at now); null until both days are valid.
 */
export function buildRange(
	kind: RangeKind,
	nowSec: number,
	tz?: string,
	custom?: { from: string; to: string }
): Range | null {
	switch (kind) {
		case 'hour':
			return { from: nowSec - 3600, to: nowSec };
		case 'today':
			return { from: dayBounds(isoDay(nowSec, tz), tz)[0], to: nowSec };
		case 'week':
			return { from: nowSec - 7 * 86400, to: nowSec };
		case 'custom': {
			if (!custom || customError(custom.from, custom.to, nowSec, tz)) return null;
			return {
				from: dayBounds(custom.from, tz)[0],
				to: Math.min(dayBounds(custom.to, tz)[1] - 1, nowSec)
			};
		}
	}
}

export function rangeLabel(kind: RangeKind, custom?: { from: string; to: string }): string {
	if (kind === 'custom' && custom?.from && custom?.to) {
		return custom.from === custom.to ? custom.from : `${custom.from} to ${custom.to}`;
	}
	return RANGE_OPTIONS.find((o) => o.v === kind)?.label.toLowerCase() ?? '';
}

export function clearConfirmCopy(label: string): string {
	return `Permanently delete your location history for ${label}? This cannot be undone, and your family loses it too.`;
}

// ------------------------------------------------------------------ delete account
export const DELETE_WORD = 'DELETE';

export function canDeleteAccount(typed: string, password: string): boolean {
	return typed.trim() === DELETE_WORD && password.length > 0;
}

export function deleteErrorCopy(status: number): string {
	if (status === 403) return 'That password is not right.';
	if (status === 0) return 'Can’t reach the server — nothing was deleted.';
	return 'Could not delete the account. Try again.';
}

// ------------------------------------------------------------------ server row
export function connectionText(
	conn: 'idle' | 'connecting' | 'live' | 'unreachable',
	latencyMs: number | null
): { tone: 'ok' | 'warn' | 'err'; text: string } {
	if (conn === 'live') {
		return { tone: 'ok', text: latencyMs != null ? `Connected · ${latencyMs} ms` : 'Connected' };
	}
	if (conn === 'unreachable') return { tone: 'err', text: 'Can’t reach the server' };
	return { tone: 'warn', text: 'Connecting…' };
}

export function hostOf(origin: string): string {
	try {
		return new URL(origin).host;
	} catch {
		return origin;
	}
}
