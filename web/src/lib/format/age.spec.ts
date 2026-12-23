import { describe, expect, it } from 'vitest';
import {
	formatAge,
	formatAgeShort,
	formatAgo,
	formatClock,
	formatCountdown,
	formatDuration,
	formatSince,
	isoDate
} from './age';

describe('formatAge', () => {
	it.each([
		[-30, 'just now'],
		[0, 'just now'],
		[59, 'just now'],
		[60, '1 min'],
		[12 * 60 + 5, '12 min'],
		[3599, '59 min'],
		[3600, '1 h'],
		[3 * 3600 + 1800, '3 h'],
		[24 * 3600, '1 d'],
		[3 * 24 * 3600 + 5, '3 d']
	])('%i s → %s', (input, expected) => {
		expect(formatAge(input)).toBe(expected);
	});
});

describe('formatAgo', () => {
	it.each([
		[-5, 'just now'],
		[9, 'just now'],
		[10, '10 s ago'],
		[40, '40 s ago'],
		[60, '1 min ago'],
		[3 * 3600, '3 h ago'],
		[2 * 86400, '2 d ago']
	])('%i s → %s', (input, expected) => {
		expect(formatAgo(input)).toBe(expected);
	});
});

describe('formatAgeShort', () => {
	it.each([
		[-1, '0s'],
		[40, '40s'],
		[12 * 60, '12m'],
		[3 * 3600, '3h'],
		[2 * 86400, '2d']
	])('%i s → %s', (input, expected) => {
		expect(formatAgeShort(input)).toBe(expected);
	});
});

describe('formatDuration', () => {
	it.each([
		[-3, '0 m'],
		[45 * 60, '45 m'],
		[3600, '1 h'],
		[6 * 3600 + 12 * 60, '6 h 12 m'],
		[3600 + 5 * 60, '1 h 05 m'],
		[48 * 3600, '2 d'],
		[51 * 3600, '2 d 3 h']
	])('%i s → %s', (input, expected) => {
		expect(formatDuration(input)).toBe(expected);
	});
});

describe('formatCountdown', () => {
	it.each([
		[600, '10:00'],
		[582, '09:42'],
		[0.2, '00:01'],
		[-4, '00:00']
	])('%d s → %s', (input, expected) => {
		expect(formatCountdown(input)).toBe(expected);
	});
});

describe('clock + dates', () => {
	// 2026-06-15T11:42:00Z
	const t = Date.UTC(2026, 5, 15, 11, 42) / 1000;
	it('formats 24 h wall-clock in a zone', () => {
		expect(formatClock(t, 'UTC')).toBe('11:42');
		expect(formatClock(t, 'Europe/Amsterdam')).toBe('13:42');
	});
	it('formatSince omits the weekday for today and adds it otherwise', () => {
		expect(formatSince(t, t + 3600, 'UTC')).toBe('11:42');
		expect(formatSince(t, t + 86400, 'UTC')).toBe('Mon 11:42');
	});
	it('isoDate respects the zone', () => {
		const lateUtc = Date.UTC(2026, 5, 15, 23, 30) / 1000;
		expect(isoDate(lateUtc, 'UTC')).toBe('2026-06-15');
		expect(isoDate(lateUtc, 'Europe/Amsterdam')).toBe('2026-06-16');
	});
});
