// Picks the Hearth style for the chosen map source: online = OpenMapTiles schema (OpenFreeMap),
// private = Protomaps schema served by the Hearth server. Used by the lazily loaded map engine only.
import type { StyleSpecification } from 'maplibre-gl';
import type { MapSource } from './source';
import { hearthStyle, type MapMode } from './style';
import { privateStyle } from './privateStyle';

export function styleFor(
	mode: MapMode,
	source: MapSource,
	origin: string = typeof location === 'undefined' ? '' : location.origin
): StyleSpecification {
	return source === 'private' ? privateStyle(mode, origin) : hearthStyle(mode);
}
