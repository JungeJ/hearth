// Great-circle helpers for the member card ("↗ 2.1 km away · NE") and camera maths.

const R = 6371008.8; // mean Earth radius, metres
const rad = (d: number) => (d * Math.PI) / 180;
const deg = (r: number) => (r * 180) / Math.PI;

export type LatLon = { lat: number; lon: number };

/** Haversine distance in metres. */
export function distanceM(a: LatLon, b: LatLon): number {
	const dLat = rad(b.lat - a.lat);
	const dLon = rad(b.lon - a.lon);
	const h =
		Math.sin(dLat / 2) ** 2 + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(dLon / 2) ** 2;
	return 2 * R * Math.asin(Math.min(1, Math.sqrt(h)));
}

/** Initial bearing from a to b in degrees [0, 360). */
export function bearingDeg(a: LatLon, b: LatLon): number {
	const y = Math.sin(rad(b.lon - a.lon)) * Math.cos(rad(b.lat));
	const x =
		Math.cos(rad(a.lat)) * Math.sin(rad(b.lat)) -
		Math.sin(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.cos(rad(b.lon - a.lon));
	return (deg(Math.atan2(y, x)) + 360) % 360;
}

const CARDINALS = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'] as const;
const ARROWS = ['↑', '↗', '→', '↘', '↓', '↙', '←', '↖'] as const;

/** 8-point compass name for a bearing. */
export function cardinal(bearing: number): (typeof CARDINALS)[number] {
	return CARDINALS[Math.round((((bearing % 360) + 360) % 360) / 45) % 8];
}

/** Arrow glyph pointing along a bearing (screen-up = north). */
export function bearingArrow(bearing: number): (typeof ARROWS)[number] {
	return ARROWS[Math.round((((bearing % 360) + 360) % 360) / 45) % 8];
}

/** "35 m", "850 m", "2.1 km", "12 km". */
export function formatDistance(m: number): string {
	if (m < 1000) return `${Math.max(0, Math.round(m / 5) * 5)} m`;
	if (m < 10_000) return `${(m / 1000).toFixed(1)} km`;
	return `${Math.round(m / 1000)} km`;
}

/** The card's distance line: "↗ 2.1 km away · NE", or "At your location" within 50 m. */
export function relativePosition(me: LatLon | null, other: LatLon | null): string | null {
	if (!me || !other) return null;
	const d = distanceM(me, other);
	if (d < 50) return 'At your location';
	const b = bearingDeg(me, other);
	return `${bearingArrow(b)} ${formatDistance(d)} away · ${cardinal(b)}`;
}

/** Offset a point by metres north/east (small-distance approximation, for camera padding). */
export function offsetM(p: LatLon, northM: number, eastM: number): LatLon {
	return {
		lat: p.lat + deg(northM / R),
		lon: p.lon + deg(eastM / (R * Math.cos(rad(p.lat))))
	};
}
