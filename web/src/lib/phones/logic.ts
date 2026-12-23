// Pure logic for the Connect-phone flow: status copy, step machine,
// manual-entry field extraction. No DOM, no network — unit-tested in logic.spec.ts.
import type { components } from '../api/schema';
import { formatAgo } from '../format/age';

export type DeviceToken = components['schemas']['DeviceToken'];
export type DeviceTokenCreated = components['schemas']['DeviceTokenCreated'];
export type Platform = 'ios' | 'android';

export const OWNTRACKS_LINKS = {
	appStore: 'https://apps.apple.com/app/owntracks/id692424691',
	playStore: 'https://play.google.com/store/apps/details?id=org.owntracks.android',
	fdroid: 'https://f-droid.org/packages/org.owntracks.android/'
} as const;

/** How often the "waiting for first location" step polls GET /me/device-tokens. */
export const POLL_MS = 5000;

export function platformOf(d: Pick<DeviceToken, 'platform'>): Platform {
	return d.platform === 'owntracks-ios' ? 'ios' : 'android';
}

export function platformName(p: Platform): string {
	return p === 'ios' ? 'iPhone' : 'Android';
}

const TRIGGERS: Record<string, string> = {
	p: 'background ping',
	c: 'region',
	C: 'moved (follow zone)',
	b: 'beacon',
	e: 'beacon',
	u: 'manual',
	t: 'timer',
	v: 'visit',
	m: 'motion',
	r: 'requested'
};

/** Human label for OwnTracks' `t` field; unknown values are dropped (never show raw codes). */
export function triggerLabel(t: string | null | undefined): string | null {
	return t ? (TRIGGERS[t] ?? null) : null;
}

export type DeviceStatus = {
	kind: 'revoked' | 'waiting' | 'connected';
	/** Short badge text. */
	label: string;
	/** Full detail line, parts joined with " · ". */
	detail: string;
};

/** Status + copy for one device at server time nowSec. */
export function deviceStatus(d: DeviceToken, nowSec: number): DeviceStatus {
	if (d.revoked_at) return { kind: 'revoked', label: 'Revoked', detail: 'Revoked' };
	if (!d.last_used_at) {
		return {
			kind: 'waiting',
			label: 'Waiting',
			detail: 'Waiting for first location'
		};
	}
	const parts = ['Connected', `last post ${formatAgo(nowSec - d.last_used_at)}`];
	if (d.last_battery_pct != null && d.last_battery_pct >= 0) parts.push(`${d.last_battery_pct}%`);
	const trig = triggerLabel(d.last_trigger);
	if (trig) parts.push(trig);
	return { kind: 'connected', label: 'Connected', detail: parts.join(' · ') };
}

export type WifiStatus = {
	kind: 'reported' | 'hidden' | 'none';
	/** The one-line status. */
	text: string;
	/** Short help, only when the phone is on Wi-Fi but does not report the network name. */
	help: string | null;
};

/** How recent a reported network name must be to count as "reported" (seconds). */
export const WIFI_FRESH_SEC = 24 * 3600;

/**
 * Whether the phone reports its Wi-Fi network (used for Wi-Fi anchoring of places). Shows the
 * network name when seen within 24 h; when the phone says it is on Wi-Fi but no name came, explains
 * what OwnTracks/Android need; otherwise "not reported yet".
 */
export function wifiStatus(d: DeviceToken, nowSec: number): WifiStatus {
	if (d.last_wifi_at != null && nowSec - d.last_wifi_at <= WIFI_FRESH_SEC) {
		const name = d.last_wifi_ssid?.trim();
		return {
			kind: 'reported',
			text: `Wi-Fi: ${name || 'connected'} · ${formatAgo(nowSec - d.last_wifi_at)}`,
			help: null
		};
	}
	if (d.last_conn === 'w') {
		return {
			kind: 'hidden',
			text: 'On Wi-Fi, but the network name isn’t reported',
			help:
				platformOf(d) === 'ios'
					? 'In Settings → OwnTracks → Location allow “Always” and turn on Precise Location.'
					: 'In OwnTracks allow precise location “Allow all the time” and keep Location turned on. Android hides the network name while a VPN is active.'
		};
	}
	return { kind: 'none', text: 'Wi-Fi: not reported yet', help: null };
}

/** Seconds as "45 s" / "12 min". */
function shortDuration(sec: number): string {
	return sec < 60 ? `${Math.round(sec)} s` : `${Math.round(sec / 60)} min`;
}

/**
 * The iPhone GPS-burst line for Settings → Phones (server: ios_bursts.go): bursts and GPS time
 * today against the daily limit, the last result and whether one runs now. Null for Android, Live
 * (GPS is on anyway) and phones the server has no data for.
 */
export function gpsStatus(d: DeviceToken, nowSec: number): string | null {
	const g = d.gps_bursts;
	if (!g || !g.enabled) return null;
	const used = g.gps_secs_today ?? 0;
	const budget = g.budget_secs ?? 0;
	const parts = [
		`GPS bursts today: ${g.today ?? 0}`,
		`${shortDuration(used)} of ${shortDuration(budget)}`
	];
	if (g.moving_enabled)
		parts.push(`GPS while moving: ${shortDuration(g.moving_secs_today ?? 0)} today`);
	if (g.in_session) parts.push('moving, GPS on');
	else if (g.active) parts.push('GPS on now');
	else if (budget > 0 && used >= budget) parts.push('daily limit reached');
	else if (g.last_result === 'ignored')
		parts.push('the iPhone did not switch GPS on: in OwnTracks turn on Allow remote configuration');
	else if (g.last_result && g.last_at != null) {
		const what =
			g.last_result === 'moved' ? 'moved' : g.last_result === 'still' ? 'not moved' : 'no GPS fix';
		parts.push(`last: ${what}, ${formatAgo(nowSec - g.last_at)}`);
	}
	return parts.join(' · ');
}

/** Active (non-revoked) devices first, newest first within each group. */
export function sortDevices(list: DeviceToken[]): DeviceToken[] {
	return [...list].sort(
		(a, b) => Number(!!a.revoked_at) - Number(!!b.revoked_at) || b.created_at - a.created_at
	);
}

/** The phone that connecting `platform` again would replace (non-revoked, same platform). */
export function replacedBy(list: DeviceToken[], platform: Platform): DeviceToken | null {
	return list.find((d) => !d.revoked_at && platformOf(d) === platform) ?? null;
}

/** True once the device with this id has posted at least one location. */
export function hasFirstLocation(list: DeviceToken[], id: string): boolean {
	return list.some((d) => d.id === id && !d.revoked_at && !!d.last_used_at);
}

/** True when the device was revoked (e.g. replaced) while we were waiting. */
export function wasRevoked(list: DeviceToken[], id: string): boolean {
	const d = list.find((x) => x.id === id);
	return !d || !!d.revoked_at;
}

// ---------------------------------------------------------------- step machine
export type Step = 'platform' | 'install' | 'setup' | 'waiting' | 'done';
export const STEPS: Step[] = ['platform', 'install', 'setup', 'waiting', 'done'];

export function nextStep(s: Step): Step {
	return STEPS[Math.min(STEPS.indexOf(s) + 1, STEPS.length - 1)];
}

/** Back is only possible before the token exists (it is shown once and cannot be re-read). */
export function prevStep(s: Step): Step | null {
	if (s === 'install') return 'platform';
	return null;
}

/** "Step 2 of 4" (the success state is not a numbered step). */
export function progressLabel(s: Step): string {
	const i = STEPS.indexOf(s);
	return s === 'done' ? 'All set' : `Step ${i + 1} of 4`;
}

export function stepTitle(s: Step, p: Platform | null): string {
	switch (s) {
		case 'platform':
			return 'Which phone are you connecting?';
		case 'install':
			return p === 'ios' ? 'Install OwnTracks on your iPhone' : 'Install OwnTracks on your Android';
		case 'setup':
			return p === 'ios' ? 'Set up OwnTracks' : 'Set up with one tap';
		case 'waiting':
			return 'Waiting for the first location';
		default:
			return 'You are on the map';
	}
}

export function installLinks(p: Platform): { label: string; href: string; primary: boolean }[] {
	return p === 'ios'
		? [{ label: 'App Store', href: OWNTRACKS_LINKS.appStore, primary: true }]
		: [
				{ label: 'Google Play', href: OWNTRACKS_LINKS.playStore, primary: true },
				{ label: 'F-Droid', href: OWNTRACKS_LINKS.fdroid, primary: false }
			];
}

export function defaultLabel(p: Platform, displayName: string): string {
	const first = displayName.trim().split(/\s+/)[0] ?? '';
	return first ? `${first}’s ${platformName(p)}` : platformName(p);
}

// ---------------------------------------------------------------- manual entry
export type ManualField = { key: string; label: string; value: string; secret?: boolean };

const MONITORING: Record<number, string> = {
	[-1]: 'Quiet',
	0: 'Manual',
	1: 'Significant',
	2: 'Move'
};

/**
 * Fields a user types into OwnTracks when the one-tap link cannot be used (iOS by default). Values
 * come straight from the server's `config` document so the manual path always matches the link.
 */
export function manualFields(c: DeviceTokenCreated): ManualField[] {
	const cfg = c.config as Record<string, unknown>;
	const str = (k: string) => {
		const v = cfg[k];
		return typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean'
			? String(v)
			: '';
	};
	return [
		{
			key: 'mode',
			label: 'Mode',
			value: cfg.mode === 3 || cfg.mode === undefined ? 'HTTP' : str('mode')
		},
		{ key: 'url', label: 'URL', value: str('url') || c.url },
		{ key: 'username', label: 'Username', value: str('username') || c.username },
		{ key: 'password', label: 'Password', value: str('password') || c.token, secret: true },
		{ key: 'deviceId', label: 'Device ID', value: str('deviceId') },
		{ key: 'tid', label: 'Tracker ID', value: str('tid') }
	].filter((f) => f.value !== '');
}

/** Switches the user must turn on by hand in the manual path (from the config document). */
export function manualToggles(c: DeviceTokenCreated): { label: string; value: string }[] {
	const cfg = c.config as Record<string, unknown>;
	const out: { label: string; value: string }[] = [];
	if (cfg.cmd) out.push({ label: 'Remote commands (cmd)', value: 'On' });
	if (cfg.remoteConfiguration) out.push({ label: 'Remote configuration', value: 'On' });
	if (typeof cfg.monitoring === 'number')
		out.push({ label: 'Monitoring', value: MONITORING[cfg.monitoring] ?? String(cfg.monitoring) });
	return out;
}

/** Is `href` an owntracks:// deep link we can safely hand to the OS? */
export function isOwnTracksLink(href: string): boolean {
	return /^owntracks:\/\/\/config\?/.test(href);
}
