// Map data endpoints. OpenFreeMap (free, no key, OpenMapTiles schema) to start; a self-hosted
// Protomaps/PMTiles extract can replace it later. Any origin used here must be
// listed in the server's MAP_TILE_ORIGINS so the CSP allows it.
export const MAP_TILEJSON_URL: string =
	(import.meta.env.VITE_MAP_TILEJSON_URL as string | undefined) ??
	'https://tiles.openfreemap.org/planet';
export const MAP_GLYPHS_URL: string =
	(import.meta.env.VITE_MAP_GLYPHS_URL as string | undefined) ??
	'https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf';

/** Fonts served by OpenFreeMap's glyph endpoint. */
export const FONT_REGULAR = ['Noto Sans Regular'];
export const FONT_BOLD = ['Noto Sans Bold'];
export const FONT_ITALIC = ['Noto Sans Italic'];

export const MAP_ATTRIBUTION_HTML =
	'<a href="https://openfreemap.org" target="_blank" rel="noopener">OpenFreeMap</a> ' +
	'<a href="https://www.openmaptiles.org/" target="_blank" rel="noopener">© OpenMapTiles</a> ' +
	'<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">© OpenStreetMap contributors</a>';

/** Private map (served by the Hearth server from the owner's PMTiles file). */
export const PRIVATE_TILEJSON_PATH = '/map/private/tiles.json';
export const PRIVATE_GLYPHS_PATH = '/map/private/fonts/{fontstack}/{range}.pbf';
export const PRIVATE_ATTRIBUTION_HTML =
	'<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">© OpenStreetMap contributors</a> · ' +
	'<a href="https://protomaps.com" target="_blank" rel="noopener">Protomaps</a>';

/** Default camera when nothing is known yet (Amsterdam, the design reference city). */
export const DEFAULT_CENTER: [number, number] = [4.8897, 52.3731];
export const DEFAULT_ZOOM = 12;
export const MEMBER_ZOOM = 15.2;
