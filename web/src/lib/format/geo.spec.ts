import { describe, expect, it } from 'vitest';
import {
	bearingArrow,
	bearingDeg,
	cardinal,
	distanceM,
	formatDistance,
	offsetM,
	relativePosition
} from './geo';

const dam = { lat: 52.3731, lon: 4.8926 }; // Dam square
const centraal = { lat: 52.3791, lon: 4.9003 };

describe('distance + bearing', () => {
	it('haversine is ~0.83 km Dam → Centraal and symmetric', () => {
		const d = distanceM(dam, centraal);
		expect(d).toBeGreaterThan(800);
		expect(d).toBeLessThan(860);
		expect(distanceM(centraal, dam)).toBeCloseTo(d, 6);
		expect(distanceM(dam, dam)).toBe(0);
	});
	it('one degree of latitude is ~111.2 km', () => {
		expect(distanceM({ lat: 0, lon: 0 }, { lat: 1, lon: 0 }) / 1000).toBeCloseTo(111.2, 0);
	});
	it('bearings for the four cardinal directions', () => {
		const o = { lat: 0, lon: 0 };
		expect(bearingDeg(o, { lat: 1, lon: 0 })).toBeCloseTo(0, 6);
		expect(bearingDeg(o, { lat: 0, lon: 1 })).toBeCloseTo(90, 6);
		expect(bearingDeg(o, { lat: -1, lon: 0 })).toBeCloseTo(180, 6);
		expect(bearingDeg(o, { lat: 0, lon: -1 })).toBeCloseTo(270, 6);
	});
	it.each([
		[0, 'N', '↑'],
		[22, 'N', '↑'],
		[23, 'NE', '↗'],
		[90, 'E', '→'],
		[135, 'SE', '↘'],
		[200, 'S', '↓'],
		[225, 'SW', '↙'],
		[270, 'W', '←'],
		[315, 'NW', '↖'],
		[359, 'N', '↑'],
		[-45, 'NW', '↖'],
		[720, 'N', '↑']
	])('%i° → %s %s', (b, name, arrow) => {
		expect(cardinal(b)).toBe(name);
		expect(bearingArrow(b)).toBe(arrow);
	});
});

describe('formatDistance', () => {
	it.each([
		[-3, '0 m'],
		[33, '35 m'],
		[850, '850 m'],
		[999, '1000 m'],
		[2100, '2.1 km'],
		[9_960, '10.0 km'],
		[12_400, '12 km']
	])('%i → %s', (m, s) => {
		expect(formatDistance(m)).toBe(s);
	});
});

describe('relativePosition', () => {
	it('is null without both points', () => {
		expect(relativePosition(null, dam)).toBeNull();
		expect(relativePosition(dam, null)).toBeNull();
	});
	it('says "At your location" within 50 m', () => {
		expect(relativePosition(dam, offsetM(dam, 30, 0))).toBe('At your location');
	});
	it('reads arrow, distance and compass point', () => {
		expect(relativePosition(dam, offsetM(dam, -1500, -1500))).toBe('↙ 2.1 km away · SW');
		expect(relativePosition(dam, offsetM(dam, 0, 400))).toBe('→ 400 m away · E');
	});
});

describe('offsetM', () => {
	it('round-trips through distanceM', () => {
		const p = offsetM(dam, 300, 400);
		expect(distanceM(dam, p)).toBeCloseTo(500, -1);
	});
});
