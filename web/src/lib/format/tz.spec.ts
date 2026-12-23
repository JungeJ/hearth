import { describe, expect, it } from 'vitest';
import { dayBounds, lastDays, tzOffsetSec } from './tz';

describe('tzOffsetSec', () => {
	it('knows CET / CEST and UTC', () => {
		expect(tzOffsetSec(Date.UTC(2026, 0, 15) / 1000, 'Europe/Amsterdam')).toBe(3600);
		expect(tzOffsetSec(Date.UTC(2026, 6, 15) / 1000, 'Europe/Amsterdam')).toBe(7200);
		expect(tzOffsetSec(Date.UTC(2026, 6, 15) / 1000, 'UTC')).toBe(0);
		expect(tzOffsetSec(Date.UTC(2026, 6, 15) / 1000, 'America/New_York')).toBe(-4 * 3600);
	});
});

describe('dayBounds', () => {
	it('is 24 h on an ordinary day', () => {
		const [s, e] = dayBounds('2026-06-15', 'Europe/Amsterdam');
		expect(s).toBe(Date.UTC(2026, 5, 14, 22) / 1000);
		expect(e - s).toBe(86400);
	});
	it('is 23 h on the spring-forward day and 25 h in autumn', () => {
		const [s1, e1] = dayBounds('2026-03-29', 'Europe/Amsterdam');
		expect(e1 - s1).toBe(23 * 3600);
		const [s2, e2] = dayBounds('2026-10-25', 'Europe/Amsterdam');
		expect(e2 - s2).toBe(25 * 3600);
	});
	it('works for UTC', () => {
		expect(dayBounds('2026-01-01', 'UTC')).toEqual([
			Date.UTC(2026, 0, 1) / 1000,
			Date.UTC(2026, 0, 2) / 1000
		]);
	});
});

describe('lastDays', () => {
	it('returns n ISO days ending today, oldest first', () => {
		const now = Date.UTC(2026, 2, 2, 12) / 1000;
		expect(lastDays(now, 3, 'UTC')).toEqual(['2026-02-28', '2026-03-01', '2026-03-02']);
	});

	it('steps calendar days across DST changes (no skipped or doubled day)', () => {
		// Amsterdam springs forward 2026-03-29 and falls back 2026-10-25; just after local midnight
		// is where a fixed 86400 s step used to land on the wrong date.
		const spring = Date.UTC(2026, 2, 29, 22, 30) / 1000; // 00:30 CEST on the 30th
		expect(lastDays(spring, 4, 'Europe/Amsterdam')).toEqual([
			'2026-03-27',
			'2026-03-28',
			'2026-03-29',
			'2026-03-30'
		]);
		const fall = Date.UTC(2026, 9, 25, 22, 30) / 1000; // 23:30 CET on the 25th
		expect(lastDays(fall, 4, 'Europe/Amsterdam')).toEqual([
			'2026-10-22',
			'2026-10-23',
			'2026-10-24',
			'2026-10-25'
		]);
		expect(lastDays(Date.UTC(2026, 10, 2, 4, 30) / 1000, 3, 'America/New_York')).toEqual([
			'2026-10-30',
			'2026-10-31',
			'2026-11-01'
		]);
	});
});
