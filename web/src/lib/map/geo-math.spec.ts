import { describe, expect, it } from 'vitest';
import { distanceM } from '../format/geo';
import {
	accuracyDiameterPx,
	circlePolygon,
	easeInOutCubic,
	lerpLngLat,
	metersPerPixel,
	visiblePadding
} from './geo-math';

describe('geo-math', () => {
	it('metersPerPixel halves per zoom level', () => {
		const z14 = metersPerPixel(52, 14);
		expect(metersPerPixel(52, 15)).toBeCloseTo(z14 / 2, 9);
		expect(metersPerPixel(0, 0)).toBeCloseTo(78271.5, 0);
	});
	it('accuracy disc is geographic but clamped', () => {
		expect(accuracyDiameterPx(null, 52, 15)).toBe(36);
		expect(accuracyDiameterPx(0, 52, 15)).toBe(36);
		const d = accuracyDiameterPx(100, 52, 15);
		expect(d).toBeGreaterThan(36);
		expect(d).toBe(Math.round((2 * 100) / metersPerPixel(52, 15)));
		expect(accuracyDiameterPx(100_000, 52, 18)).toBe(800);
	});
	it('easeInOutCubic hits endpoints and midpoint', () => {
		expect(easeInOutCubic(0)).toBe(0);
		expect(easeInOutCubic(0.5)).toBe(0.5);
		expect(easeInOutCubic(1)).toBe(1);
		expect(easeInOutCubic(0.25)).toBeLessThan(0.25);
	});
	it('lerpLngLat', () => {
		expect(lerpLngLat([0, 0], [10, 20], 0.5)).toEqual([5, 10]);
	});
	it('visiblePadding rounds and floors at 0', () => {
		expect(visiblePadding(180.4, -5)).toEqual({ top: 180, bottom: 0, left: 24, right: 24 });
	});
	it('circlePolygon is closed and has the right radius', () => {
		const ring = circlePolygon(4.89, 52.37, 150, 24);
		expect(ring).toHaveLength(25);
		expect(ring[0]).toEqual(ring[24]);
		for (const [lon, lat] of ring) {
			expect(distanceM({ lat: 52.37, lon: 4.89 }, { lat, lon })).toBeCloseTo(150, -1);
		}
	});
});
