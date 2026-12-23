import { describe, expect, it } from 'vitest';
import type { LocationPoint } from '../api/types';
import type { DeviceToken } from '../phones/logic';
import {
	CHECKLIST,
	batterySeries,
	buildReport,
	checklistProgress,
	drainPct,
	parseChecks,
	phoneReport,
	postHealth,
	sparkline,
	updatesPerHour
} from './logic';

const P = (t: number, pct: number | null, charging = false): LocationPoint =>
	({
		lat: 0,
		lon: 0,
		recorded_at: t,
		battery_pct: pct,
		battery_charging: charging
	}) as LocationPoint;

describe('battery', () => {
	it('keeps samples with a known level, sorted', () => {
		const s = batterySeries([P(20, 50), P(10, null), P(5, 60)]);
		expect(s.map((x) => x.t)).toEqual([5, 20]);
	});
	it('drain ignores charging and rises', () => {
		const s = batterySeries([P(0, 90), P(1, 80), P(2, 85, true), P(3, 95, true), P(4, 90)]);
		expect(drainPct(s)).toBe(10);
		expect(drainPct(s.slice(0, 1))).toBeNull();
	});
	it('builds sparkline paths and charging bands', () => {
		const s = batterySeries([P(0, 100), P(50, 50), P(75, 60, true), P(100, 70, true)]);
		const sp = sparkline(s, 0, 100, 100, 40)!;
		expect(sp.line.startsWith('M0 3')).toBe(true);
		expect(sp.area.endsWith('Z')).toBe(true);
		expect(sp.charging).toEqual([[75, 25]]);
		expect([sp.min, sp.max]).toEqual([50, 100]);
		expect(sparkline(s.slice(0, 1), 0, 100, 100, 40)).toBeNull();
	});
});

describe('updatesPerHour', () => {
	it('buckets the last 24 hours, newest last', () => {
		const now = 100000;
		const b = updatesPerHour(
			[P(now - 10, 1), P(now - 3500, 1), P(now - 3700, 1), P(now - 90000, 1)],
			now
		);
		expect(b).toHaveLength(24);
		expect(b[23]).toBe(2);
		expect(b[22]).toBe(1);
		expect(b.reduce((a, c) => a + c, 0)).toBe(3);
	});
});

describe('postHealth', () => {
	it('grades by age', () => {
		expect(postHealth(null, 1000).tone).toBe('idle');
		expect(postHealth(1000 - 60, 1000).tone).toBe('ok');
		expect(postHealth(1000, 1000 + 3600).tone).toBe('warn');
		expect(postHealth(0, 7 * 3600).tone).toBe('err');
	});
});

describe('checklist + report', () => {
	it('parses stored checks defensively and counts progress', () => {
		expect(parseChecks(null)).toEqual({});
		expect(parseChecks('nope')).toEqual({});
		expect(parseChecks('[1]')).toEqual({});
		expect(parseChecks('{"cmd":true,"x":3}')).toEqual({ cmd: true });
		expect(checklistProgress({ cmd: true, location: true })).toEqual({
			done: 2,
			total: CHECKLIST.length
		});
	});
	it('names iPhone and Android in every item the same way', () => {
		for (const c of CHECKLIST.filter((c) => c.id !== 'running' && c.id !== 'cmd')) {
			expect(c.how).toMatch(/iPhone/);
			expect(c.how).toMatch(/Android/);
		}
	});
	it('report has no secrets and carries the phone state', () => {
		const d = {
			id: 'x',
			device_id: 'd',
			platform: 'owntracks-ios',
			label: 'My phone',
			created_at: 1,
			last_used_at: 900,
			last_battery_pct: 40,
			last_trigger: 'p'
		} as DeviceToken;
		const ph = phoneReport(d, 1000);
		expect(ph).toMatchObject({
			platform: 'iPhone',
			lastPostAgeSec: 100,
			lastTrigger: 'background ping'
		});
		const json = JSON.parse(
			buildReport({
				nowSec: 1000,
				member: 'Me',
				phones: [ph],
				series: batterySeries([P(0, 90), P(10, 80)]),
				perHour: [1],
				checks: { cmd: true },
				appVersion: '1.0'
			})
		) as { battery24h: unknown; checklist: Record<string, boolean> };
		expect(json.battery24h).toMatchObject({ samples: 2, first: 90, last: 80, drainPct: 10 });
		expect(json.checklist.cmd).toBe(true);
		expect(json.checklist.location).toBe(false);
		expect(JSON.stringify(json)).not.toMatch(/token|"lat"|"lon"/i);
	});
});
