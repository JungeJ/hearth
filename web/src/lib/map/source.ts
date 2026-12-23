// Which map the device draws: "online" (OpenFreeMap, whole world) or "private" (tiles served by the
// Hearth server from the owner's PMTiles file). Pure logic; the reactive store is
// source.svelte.ts.
export type MapSource = 'online' | 'private';
/** [west, south, east, north] in degrees. */
export type Bounds = [number, number, number, number];
export type PrivateMapInfo = {
	available: boolean;
	bounds: Bounds | null;
	updatedAt: string | null;
};

export const MAP_SOURCE_KEY = 'hearth.mapSource';
export const PRIVATE_PATH = '/map/private';
export const NO_PRIVATE_MAP: PrivateMapInfo = { available: false, bounds: null, updatedAt: null };

export function parseMapSource(raw: string | null | undefined): MapSource {
	return raw === 'private' ? 'private' : 'online';
}

/** The stored choice, unless it needs a map the server does not have (then: online). */
export function effectiveSource(pref: MapSource, available: boolean): MapSource {
	return pref === 'private' && available ? 'private' : 'online';
}

/** Read `private_map` from a `GET /config` body (anything malformed counts as "no map"). */
export function parsePrivateMap(cfg: unknown): PrivateMapInfo {
	const pm = (cfg as { private_map?: unknown } | null | undefined)?.private_map as
		{ available?: unknown; bounds?: unknown; updated_at?: unknown } | undefined;
	if (!pm || pm.available !== true) return NO_PRIVATE_MAP;
	const b = pm.bounds;
	const bounds =
		Array.isArray(b) && b.length === 4 && b.every((n) => typeof n === 'number' && isFinite(n))
			? (b as Bounds)
			: null;
	return {
		available: true,
		bounds,
		updatedAt: typeof pm.updated_at === 'string' ? pm.updated_at : null
	};
}

/** Is the point inside the bounds? Unknown bounds count as inside (no note is shown). */
export function inBounds(lon: number, lat: number, b: Bounds | null): boolean {
	if (!b) return true;
	return lon >= b[0] && lon <= b[2] && lat >= b[1] && lat <= b[3];
}

/** MapLibre transformRequest: add the session token to requests for the Hearth private map only. */
export function privateRequestTransform(origin: string, token: () => string | null) {
	const prefix = `${origin}${PRIVATE_PATH}/`;
	return (url: string): { url: string; headers?: Record<string, string> } => {
		const t = url.startsWith(prefix) ? token() : null;
		return t ? { url, headers: { Authorization: `Bearer ${t}` } } : { url };
	};
}
