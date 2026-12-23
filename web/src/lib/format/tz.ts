// Time-zone helpers for day timelines (member's own zone).

/** Offset of a zone from UTC at an instant, in seconds (e.g. +3600 for CET). */
export function tzOffsetSec(epochSec: number, timeZone?: string): number {
	const parts = new Intl.DateTimeFormat('en-US', {
		timeZone,
		hourCycle: 'h23',
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit'
	}).formatToParts(new Date(epochSec * 1000));
	const get = (t: string) => Number(parts.find((p) => p.type === t)?.value ?? 0);
	const asUtc = Date.UTC(
		get('year'),
		get('month') - 1,
		get('day'),
		get('hour'),
		get('minute'),
		get('second')
	);
	return Math.round(asUtc / 1000 - Math.floor(epochSec));
}

/** [start, end) Unix seconds of a calendar day (YYYY-MM-DD) in a zone; DST-aware. */
export function dayBounds(isoDay: string, timeZone?: string): [number, number] {
	const [y, m, d] = isoDay.split('-').map(Number);
	const localMidnight = (dd: number) => {
		const guess = Date.UTC(y, m - 1, dd) / 1000;
		let t = guess - tzOffsetSec(guess, timeZone);
		t = guess - tzOffsetSec(t, timeZone);
		return t;
	};
	return [localMidnight(d), localMidnight(d + 1)];
}

/** ISO dates for the last n days ending today (oldest first). */
export function lastDays(nowSec: number, n: number, timeZone?: string): string[] {
	const fmt = new Intl.DateTimeFormat('en-CA', {
		timeZone,
		year: 'numeric',
		month: '2-digit',
		day: '2-digit'
	});
	// Today's calendar date in the zone, then step whole calendar days (a DST day is 23 or 25 h).
	const [y, m, d] = fmt
		.format(new Date(nowSec * 1000))
		.split('-')
		.map(Number);
	const out: string[] = [];
	for (let i = n - 1; i >= 0; i--)
		out.push(new Date(Date.UTC(y, m - 1, d - i)).toISOString().slice(0, 10));
	return out;
}
