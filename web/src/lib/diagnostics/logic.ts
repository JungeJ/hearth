// Pure logic for Diagnostics (phones report via OwnTracks,
// so this shows what the server knows about each phone). No DOM, no network.
import type { LocationPoint } from '../api/types';
import type { DeviceToken } from '../phones/logic';
import { deviceStatus, platformName, platformOf, triggerLabel } from '../phones/logic';

export type BatteryPoint = { t: number; pct: number; charging: boolean };

/** Battery samples (percent known) in time order. */
export function batterySeries(points: LocationPoint[]): BatteryPoint[] {
	return points
		.filter((p) => p.battery_pct != null && p.battery_pct >= 0)
		.map((p) => ({
			t: p.recorded_at,
			pct: p.battery_pct as number,
			charging: !!p.battery_charging
		}))
		.sort((a, b) => a.t - b.t);
}

export type Spark = {
	line: string;
	area: string;
	/** Charging intervals as [x, width] in the same coordinate space. */
	charging: [number, number][];
	min: number;
	max: number;
};

const r1 = (n: number) => Math.round(n * 10) / 10;

/** SVG path data for a battery curve over [from, to] in a w×h box (0..100 % on the y axis). */
export function sparkline(
	series: BatteryPoint[],
	from: number,
	to: number,
	w: number,
	h: number,
	pad = 3
): Spark | null {
	if (series.length < 2) return null;
	const span = Math.max(1, to - from);
	const x = (t: number) => r1(((Math.min(Math.max(t, from), to) - from) / span) * w);
	const y = (p: number) => r1(pad + (1 - Math.min(100, Math.max(0, p)) / 100) * (h - 2 * pad));
	const pts = series.map((s) => `${x(s.t)} ${y(s.pct)}`);
	const line = `M${pts.join(' L')}`;
	const area = `${line} L${x(series[series.length - 1].t)} ${h} L${x(series[0].t)} ${h} Z`;
	const charging: [number, number][] = [];
	for (let i = 0; i < series.length; i++) {
		if (!series[i].charging) continue;
		const a = series[i].t;
		let j = i;
		while (j + 1 < series.length && series[j + 1].charging) j++;
		const b = j + 1 < series.length ? series[j + 1].t : series[j].t;
		charging.push([x(a), Math.max(2, r1(x(b) - x(a)))]);
		i = j;
	}
	const pcts = series.map((s) => s.pct);
	return { line, area, charging, min: Math.min(...pcts), max: Math.max(...pcts) };
}

/** Percentage points lost while not charging (sum of discharging drops), or null with < 2 samples. */
export function drainPct(series: BatteryPoint[]): number | null {
	if (series.length < 2) return null;
	let drop = 0;
	for (let i = 1; i < series.length; i++) {
		const d = series[i - 1].pct - series[i].pct;
		if (d > 0 && !series[i].charging && !series[i - 1].charging) drop += d;
	}
	return drop;
}

/** Posts per hour bucket over the window ending at `to` (oldest first, `hours` buckets). */
export function updatesPerHour(points: LocationPoint[], to: number, hours = 24): number[] {
	const out = new Array<number>(hours).fill(0);
	for (const p of points) {
		const age = to - p.recorded_at;
		if (age < 0 || age >= hours * 3600) continue;
		out[hours - 1 - Math.floor(age / 3600)]++;
	}
	return out;
}

export type Health = 'ok' | 'warn' | 'err' | 'idle';

/** Freshness of the last post from the phone (OwnTracks may post rarely when the phone is still). */
export function postHealth(
	lastPostSec: number | null,
	nowSec: number
): { tone: Health; label: string } {
	if (lastPostSec == null) return { tone: 'idle', label: 'No post yet' };
	const age = nowSec - lastPostSec;
	if (age <= 30 * 60) return { tone: 'ok', label: 'Fresh' };
	if (age <= 6 * 3600) return { tone: 'warn', label: 'Quiet' };
	return { tone: 'err', label: 'Silent' };
}

// ------------------------------------------------------------------ checklist
export type CheckItem = { id: string; title: string; how: string };

/** Same items and wording for iPhone and Android; the "how" line names both platforms' paths. */
export const CHECKLIST: CheckItem[] = [
	{
		id: 'location',
		title: 'Location is set to Always, with Precise on',
		how: 'iPhone: Settings → OwnTracks → Location. Android: Settings → Apps → OwnTracks → Permissions → Location.'
	},
	{
		id: 'battery',
		title: 'Background activity is allowed',
		how: 'iPhone: Background App Refresh on. Android: battery set to Unrestricted for OwnTracks.'
	},
	{
		id: 'running',
		title: 'OwnTracks has not been force-quit',
		how: 'Do not swipe OwnTracks away from the app switcher; open it once after a restart.'
	},
	{
		id: 'cmd',
		title: 'Remote commands (cmd) are on',
		how: 'OwnTracks → Preferences → Advanced → Allow remote commands. Needed for the Ping button.'
	}
];

export const CHECKS_KEY = 'hearth.diag.checks';

export function parseChecks(raw: string | null): Record<string, boolean> {
	if (!raw) return {};
	try {
		const v = JSON.parse(raw) as unknown;
		if (!v || typeof v !== 'object') return {};
		return Object.fromEntries(
			Object.entries(v as Record<string, unknown>).filter(([, x]) => typeof x === 'boolean')
		) as Record<string, boolean>;
	} catch {
		return {};
	}
}

export function checklistProgress(checks: Record<string, boolean>): {
	done: number;
	total: number;
} {
	return { done: CHECKLIST.filter((c) => checks[c.id]).length, total: CHECKLIST.length };
}

// ------------------------------------------------------------------ report
export type PhoneReport = {
	label: string;
	platform: string;
	status: string;
	lastPostAt: number | null;
	lastPostAgeSec: number | null;
	lastBatteryPct: number | null;
	lastTrigger: string | null;
};

export function phoneReport(d: DeviceToken, nowSec: number): PhoneReport {
	return {
		label: d.label || platformName(platformOf(d)),
		platform: platformName(platformOf(d)),
		status: deviceStatus(d, nowSec).label,
		lastPostAt: d.last_used_at ?? null,
		lastPostAgeSec: d.last_used_at ? Math.max(0, nowSec - d.last_used_at) : null,
		lastBatteryPct: d.last_battery_pct ?? null,
		lastTrigger: triggerLabel(d.last_trigger)
	};
}

/** Pretty JSON for "Copy diagnostics" — no tokens, no coordinates. */
export function buildReport(input: {
	nowSec: number;
	member: string;
	phones: PhoneReport[];
	series: BatteryPoint[];
	perHour: number[];
	checks: Record<string, boolean>;
	appVersion: string;
}): string {
	const drain = drainPct(input.series);
	return JSON.stringify(
		{
			generatedAt: input.nowSec,
			app: input.appVersion,
			member: input.member,
			phones: input.phones,
			battery24h: {
				samples: input.series.length,
				first: input.series[0]?.pct ?? null,
				last: input.series[input.series.length - 1]?.pct ?? null,
				drainPct: drain
			},
			updatesPerHour24h: input.perHour,
			checklist: Object.fromEntries(CHECKLIST.map((c) => [c.id, !!input.checks[c.id]]))
		},
		null,
		2
	);
}
