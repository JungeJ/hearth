/**
 * Compact relative age used in freshness copy, e.g. "updated 12 min ago",
 * "stale — 3 h". Input is the age in whole seconds; negative ages (clock skew) count as 0.
 */
export function formatAge(seconds: number): string {
	const s = Math.max(0, Math.floor(seconds));
	if (s < 60) return 'just now';
	const min = Math.floor(s / 60);
	if (min < 60) return `${min} min`;
	const h = Math.floor(min / 60);
	if (h < 24) return `${h} h`;
	return `${Math.floor(h / 24)} d`;
}

/**
 * "40 s ago" / "12 min ago" / "3 h ago" / "2 d ago"; under 10 s reads "just now". Seconds are
 * shown only in the first minute, where they matter for a live (moving) member.
 */
export function formatAgo(seconds: number): string {
	const s = Math.max(0, Math.floor(seconds));
	if (s < 10) return 'just now';
	if (s < 60) return `${s} s ago`;
	return `${formatAge(s)} ago`;
}

/** Short age for marker callouts: "40s", "12m", "3h", "2d". */
export function formatAgeShort(seconds: number): string {
	const s = Math.max(0, Math.floor(seconds));
	if (s < 60) return `${s}s`;
	if (s < 3600) return `${Math.floor(s / 60)}m`;
	if (s < 86400) return `${Math.floor(s / 3600)}h`;
	return `${Math.floor(s / 86400)}d`;
}

/** Duration for timeline rows and stat tiles: "45 m", "6 h 12 m", "2 d 3 h". */
export function formatDuration(seconds: number): string {
	const s = Math.max(0, Math.floor(seconds));
	const m = Math.floor(s / 60);
	if (m < 60) return `${m} m`;
	const h = Math.floor(m / 60);
	if (h < 24) return m % 60 ? `${h} h ${String(m % 60).padStart(2, '0')} m` : `${h} h`;
	const d = Math.floor(h / 24);
	return h % 24 ? `${d} d ${h % 24} h` : `${d} d`;
}

/** mm:ss countdown for the ping cooldown ("09:42"). */
export function formatCountdown(seconds: number): string {
	const s = Math.max(0, Math.ceil(seconds));
	return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`;
}

/** Wall-clock time of a Unix timestamp, 24 h "13:42" (optionally in a given IANA zone). */
export function formatClock(epochSec: number, timeZone?: string): string {
	return new Intl.DateTimeFormat('en-GB', {
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
		timeZone
	}).format(new Date(epochSec * 1000));
}

/** "13:42" if the timestamp is today (in timeZone), otherwise "Tue 13:42". */
export function formatSince(epochSec: number, nowSec: number, timeZone?: string): string {
	const day = (t: number) =>
		new Intl.DateTimeFormat('en-CA', { timeZone, dateStyle: 'short' }).format(new Date(t * 1000));
	const clock = formatClock(epochSec, timeZone);
	if (day(epochSec) === day(nowSec)) return clock;
	const wd = new Intl.DateTimeFormat('en-GB', { weekday: 'short', timeZone }).format(
		new Date(epochSec * 1000)
	);
	return `${wd} ${clock}`;
}

/** ISO calendar date (YYYY-MM-DD) of a timestamp in a zone — the /timeline `date` parameter. */
export function isoDate(epochSec: number, timeZone?: string): string {
	return new Intl.DateTimeFormat('en-CA', {
		timeZone,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit'
	}).format(new Date(epochSec * 1000));
}
