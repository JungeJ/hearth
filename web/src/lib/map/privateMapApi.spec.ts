import { describe, expect, it } from 'vitest';
import {
	areaNames,
	estimateTotal,
	formatBytes,
	formatDate,
	initialSelection,
	mapSummary,
	parseStatus,
	progressPct,
	toggleArea
} from './privateMapApi';

const cat = [
	{ id: 'netherlands', name: 'Netherlands', bounds: [3, 50, 8, 54], est_bytes: 400e6 },
	{ id: 'belgium', name: 'Belgium', bounds: [2, 49, 7, 52], est_bytes: 300e6 },
	{ id: 'germany', name: 'Germany', bounds: [5, 47, 16, 56], est_bytes: 1.9e9 }
];
const idle = (o: object = {}) =>
	parseStatus({ available: false, areas: [], catalogue: cat, job: { state: 'idle' }, ...o });

describe('formatBytes', () => {
	it('formats KB, MB and GB', () => {
		expect(formatBytes(0)).toBe('0 MB');
		expect(formatBytes(12_000)).toBe('12 KB');
		expect(formatBytes(850e6)).toBe('850 MB');
		expect(formatBytes(1.4e9)).toBe('1.4 GB');
		expect(formatBytes(12.6e9)).toBe('13 GB');
		expect(formatBytes(NaN)).toBe('0 MB');
	});
});

describe('progressPct', () => {
	it('is a clamped whole percent', () => {
		expect(progressPct(0, 0)).toBe(0);
		expect(progressPct(50, 200)).toBe(25);
		expect(progressPct(199, 200)).toBe(99);
		expect(progressPct(300, 200)).toBe(100);
		expect(progressPct(-5, 200)).toBe(0);
	});
});

describe('selection helpers', () => {
	it('preselects the Netherlands when no map exists, else the current areas', () => {
		expect(initialSelection(idle())).toEqual(['netherlands']);
		expect(initialSelection(idle({ available: true, areas: ['belgium'] }))).toEqual(['belgium']);
		expect(initialSelection(parseStatus({ catalogue: [cat[1]] }))).toEqual(['belgium']);
		expect(initialSelection(parseStatus({}))).toEqual([]);
	});
	it('toggles and sums', () => {
		expect(toggleArea(['a'], 'b')).toEqual(['a', 'b']);
		expect(toggleArea(['a', 'b'], 'a')).toEqual(['b']);
		const c = idle().catalogue;
		expect(estimateTotal(c, ['netherlands', 'belgium'])).toBe(700e6);
		expect(estimateTotal(c, [])).toBe(0);
	});
	it('names areas, falling back to the id', () => {
		expect(areaNames(idle().catalogue, ['netherlands', 'xx'])).toBe('Netherlands, xx');
	});
});

describe('parseStatus', () => {
	it('survives garbage', () => {
		const s = parseStatus(null);
		expect(s.available).toBe(false);
		expect(s.job.state).toBe('idle');
		expect(s.catalogue).toEqual([]);
		expect(parseStatus({ job: { state: 'weird' } }).job.state).toBe('idle');
	});
	it('reads a running job', () => {
		const s = parseStatus({
			job: { state: 'running', done_bytes: 5, total_bytes: 10, areas: ['a'] }
		});
		expect(s.job).toMatchObject({ state: 'running', done_bytes: 5, total_bytes: 10, areas: ['a'] });
		expect(parseStatus({ job: { state: 'failed', error: 'boom' } }).job.error).toBe('boom');
	});
});

describe('summary', () => {
	it('builds the line, leaving out unknown parts', () => {
		expect(mapSummary('Netherlands', '14 Dec 2026')).toBe(
			'Private map: Netherlands, updated 14 Dec 2026'
		);
		expect(mapSummary('', '14 Dec 2026')).toBe('Private map: updated 14 Dec 2026');
		expect(mapSummary('Belgium', null)).toBe('Private map: Belgium');
		expect(formatDate(null)).toBeNull();
		expect(formatDate('nope')).toBeNull();
		expect(formatDate('2026-12-14T10:00:00Z')).toMatch(/2026/);
	});
});

describe('errorMessage', () => {
	it('returns the server message from an error envelope (e.g. 507 insufficient_storage)', async () => {
		const { errorMessage } = await import('./privateMapApi');
		expect(
			errorMessage({
				error: { code: 'insufficient_storage', message: ' Not enough free disk space. ' }
			})
		).toBe('Not enough free disk space.');
		expect(errorMessage({ error: {} })).toBeUndefined();
		expect(errorMessage(null)).toBeUndefined();
	});
});
