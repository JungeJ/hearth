// Pure camera/marker maths shared by the map chunk and unit tests.

/** Metres per CSS pixel at a latitude and zoom (MapLibre uses 512 px tiles). */
export function metersPerPixel(lat: number, zoom: number): number {
	return (40075016.686 * Math.cos((lat * Math.PI) / 180)) / (512 * 2 ** zoom);
}

/** Accuracy-disc diameter in px: geographic radius, clamped to [18, 400] px radius. */
export function accuracyDiameterPx(accuracyM: number | null, lat: number, zoom: number): number {
	const r = accuracyM && accuracyM > 0 ? accuracyM / metersPerPixel(lat, zoom) : 0;
	return Math.round(2 * Math.min(400, Math.max(18, r)));
}

export const easeInOutCubic = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2);

/** Interpolate between two [lon, lat] positions (short distances; no antimeridian handling). */
export function lerpLngLat(a: [number, number], b: [number, number], t: number): [number, number] {
	return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t];
}

/**
 * Camera padding so a fly-to target lands centred in the visible map window between the floating
 * top chrome and the bottom sheet (decisions.md Decision 4).
 */
export function visiblePadding(topChromePx: number, sheetPx: number, sidePx = 24) {
	return {
		top: Math.max(0, Math.round(topChromePx)),
		bottom: Math.max(0, Math.round(sheetPx)),
		left: sidePx,
		right: sidePx
	};
}

/** GeoJSON polygon approximating a geographic circle (place radius discs). */
export function circlePolygon(
	lon: number,
	lat: number,
	radiusM: number,
	steps = 48
): [number, number][] {
	const out: [number, number][] = [];
	const dLat = radiusM / 111_320;
	const dLon = radiusM / (111_320 * Math.cos((lat * Math.PI) / 180));
	for (let i = 0; i <= steps; i++) {
		const a = (i / steps) * 2 * Math.PI;
		out.push([lon + dLon * Math.cos(a), lat + dLat * Math.sin(a)]);
	}
	return out;
}
