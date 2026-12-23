// The Hearth map style — "Warm Cartography" as one MapLibre style object in
// light + dark, built on the OpenMapTiles vector schema served by OpenFreeMap. Colours come from
// tokens.json so the map and the UI share one palette.
import type { ExpressionSpecification, LayerSpecification, StyleSpecification } from 'maplibre-gl';
import tokens from '../design/tokens.json';
import {
	FONT_BOLD,
	FONT_ITALIC,
	FONT_REGULAR,
	MAP_ATTRIBUTION_HTML,
	MAP_GLYPHS_URL,
	MAP_TILEJSON_URL
} from './config';

export type MapMode = 'light' | 'dark';
type MapColors = { [K in keyof typeof tokens.map]: string };

export function mapColors(mode: MapMode): MapColors {
	const out = {} as Record<string, string>;
	for (const [k, v] of Object.entries(tokens.map)) out[k] = v[mode];
	return out as MapColors;
}

const SRC = 'omt';
const NAME: ExpressionSpecification = ['coalesce', ['get', 'name:latin'], ['get', 'name']];

/** Exponential width ramp (base 1.6) between zoom stops: [[z, px], ...]. */
function ramp(stops: [number, number][], base = 1.6): ExpressionSpecification {
	return [
		'interpolate',
		['exponential', base],
		['zoom'],
		...stops.flat()
	] as ExpressionSpecification;
}

const ROAD_CLASSES = {
	highway: ['motorway', 'trunk'],
	major: ['primary', 'secondary'],
	tertiary: ['tertiary'],
	minor: ['minor', 'service', 'track']
} as const;

const inClass = (classes: readonly string[]): ExpressionSpecification => [
	'match',
	['get', 'class'],
	[...classes],
	true,
	false
];

const notTunnel: ExpressionSpecification = ['!=', ['get', 'brunnel'], 'tunnel'];

/**
 * The online Hearth style (OpenMapTiles schema via OpenFreeMap). The private map uses the Protomaps
 * schema and has its own style, privateStyle.ts; pick between them with styleFor() in styles.ts.
 */
export function hearthStyle(mode: MapMode): StyleSpecification {
	const ep = {
		tilejson: MAP_TILEJSON_URL,
		glyphs: MAP_GLYPHS_URL,
		attribution: MAP_ATTRIBUTION_HTML
	};
	const c = mapColors(mode);
	const dark = mode === 'dark';

	const roadWidths = {
		highway: ramp([
			[6, 0.8],
			[10, 2],
			[14, 6],
			[18, 26]
		]),
		major: ramp([
			[8, 0.6],
			[12, 2],
			[14, 4.5],
			[18, 22]
		]),
		tertiary: ramp([
			[11, 0.6],
			[13, 1.6],
			[15, 4],
			[18, 17]
		]),
		minor: ramp([
			[13, 0.5],
			[15, 2.2],
			[18, 12]
		])
	};
	const roadLayers: LayerSpecification[] = [];
	const order: (keyof typeof ROAD_CLASSES)[] = ['minor', 'tertiary', 'major', 'highway'];
	const minz = { minor: 12.5, tertiary: 10.5, major: 7, highway: 5 };
	// Casings first (all classes), then fills, so junctions merge cleanly.
	for (const k of order) {
		roadLayers.push({
			id: `road-${k}-casing`,
			type: 'line',
			source: SRC,
			'source-layer': 'transportation',
			minzoom: Math.max(minz[k], k === 'minor' ? 14 : 11),
			filter: ['all', inClass(ROAD_CLASSES[k]), notTunnel],
			layout: { 'line-cap': 'round', 'line-join': 'round' },
			paint: {
				'line-color': k === 'highway' ? c['road-highway-casing'] : c['road-casing'],
				'line-gap-width': roadWidths[k],
				'line-width': ramp([
					[12, 0.5],
					[16, 1.2],
					[18, 2]
				]),
				'line-opacity': dark ? 0.9 : 1
			}
		});
	}
	for (const k of order) {
		roadLayers.push({
			id: `road-${k}`,
			type: 'line',
			source: SRC,
			'source-layer': 'transportation',
			minzoom: minz[k],
			filter: ['all', inClass(ROAD_CLASSES[k]), notTunnel],
			layout: { 'line-cap': 'round', 'line-join': 'round' },
			paint: {
				'line-color':
					k === 'highway' ? c['road-highway'] : k === 'minor' ? c['road-minor'] : c['road-major'],
				'line-width': roadWidths[k]
			}
		});
	}

	const layers: LayerSpecification[] = [
		{ id: 'background', type: 'background', paint: { 'background-color': c.land } },
		{
			id: 'landuse-residential',
			type: 'fill',
			source: SRC,
			'source-layer': 'landuse',
			filter: ['match', ['get', 'class'], ['residential', 'suburb', 'neighbourhood'], true, false],
			paint: {
				'fill-color': c['landuse-residential'],
				'fill-opacity': ['interpolate', ['linear'], ['zoom'], 10, 0, 12, 1]
			}
		},
		{
			id: 'landuse-commercial',
			type: 'fill',
			source: SRC,
			'source-layer': 'landuse',
			filter: [
				'match',
				['get', 'class'],
				['commercial', 'retail', 'industrial', 'railway', 'garages'],
				true,
				false
			],
			paint: { 'fill-color': c['landuse-commercial'], 'fill-opacity': 0.8 }
		},
		{
			id: 'landcover-sand',
			type: 'fill',
			source: SRC,
			'source-layer': 'landcover',
			filter: ['==', ['get', 'class'], 'sand'],
			paint: { 'fill-color': c.sand }
		},
		{
			id: 'landcover-grass',
			type: 'fill',
			source: SRC,
			'source-layer': 'landcover',
			filter: ['match', ['get', 'class'], ['grass', 'farmland', 'wetland'], true, false],
			paint: { 'fill-color': c.grass, 'fill-opacity': 0.7 }
		},
		{
			id: 'landcover-wood',
			type: 'fill',
			source: SRC,
			'source-layer': 'landcover',
			filter: ['==', ['get', 'class'], 'wood'],
			paint: {
				'fill-color': c.wood,
				'fill-opacity': ['interpolate', ['linear'], ['zoom'], 8, 0.5, 13, 0.9]
			}
		},
		{
			id: 'landuse-green',
			type: 'fill',
			source: SRC,
			'source-layer': 'landuse',
			filter: [
				'match',
				['get', 'class'],
				['park', 'cemetery', 'pitch', 'playground', 'garden', 'stadium'],
				true,
				false
			],
			paint: { 'fill-color': c.park, 'fill-opacity': 0.9 }
		},
		{
			id: 'park',
			type: 'fill',
			source: SRC,
			'source-layer': 'park',
			paint: { 'fill-color': c.park, 'fill-opacity': 0.75 }
		},
		{
			id: 'waterway',
			type: 'line',
			source: SRC,
			'source-layer': 'waterway',
			filter: ['!=', ['get', 'brunnel'], 'tunnel'],
			layout: { 'line-cap': 'round', 'line-join': 'round' },
			paint: {
				'line-color': c.water,
				'line-width': [
					'interpolate',
					['exponential', 1.6],
					['zoom'],
					10,
					['match', ['get', 'class'], ['river', 'canal'], 0.8, 0.2],
					14,
					['match', ['get', 'class'], ['river', 'canal'], 4, 1],
					18,
					['match', ['get', 'class'], ['river', 'canal'], 24, 4]
				] as ExpressionSpecification
			}
		},
		{
			id: 'water',
			type: 'fill',
			source: SRC,
			'source-layer': 'water',
			filter: ['!=', ['get', 'intermittent'], 1],
			paint: { 'fill-color': c.water, 'fill-antialias': true }
		},
		{
			id: 'water-shore',
			type: 'line',
			source: SRC,
			'source-layer': 'water',
			minzoom: 12,
			paint: {
				'line-color': c['water-line'],
				'line-width': ramp([
					[12, 0.4],
					[17, 1.2]
				]),
				'line-opacity': 0.8
			}
		},
		{
			id: 'aeroway-runway',
			type: 'line',
			source: SRC,
			'source-layer': 'aeroway',
			minzoom: 11,
			filter: ['==', ['get', 'class'], 'runway'],
			paint: {
				'line-color': c['road-major'],
				'line-width': ramp([
					[11, 2],
					[16, 40]
				])
			}
		},
		{
			id: 'building',
			type: 'fill',
			source: SRC,
			'source-layer': 'building',
			minzoom: 13.5,
			paint: {
				'fill-color': c.building,
				'fill-outline-color': c['building-outline'],
				'fill-opacity': ['interpolate', ['linear'], ['zoom'], 13.5, 0, 15, 1]
			}
		},
		{
			id: 'road-path',
			type: 'line',
			source: SRC,
			'source-layer': 'transportation',
			minzoom: 14.5,
			filter: ['==', ['get', 'class'], 'path'],
			layout: { 'line-cap': 'round', 'line-join': 'round' },
			paint: {
				'line-color': c.path,
				'line-width': ramp([
					[15, 0.8],
					[18, 2.4]
				]),
				'line-dasharray': [1.5, 1.5]
			}
		},
		...roadLayers,
		{
			id: 'rail',
			type: 'line',
			source: SRC,
			'source-layer': 'transportation',
			minzoom: 11,
			filter: ['all', ['match', ['get', 'class'], ['rail', 'transit'], true, false], notTunnel],
			paint: {
				'line-color': c.rail,
				'line-width': ramp([
					[11, 0.6],
					[16, 1.6],
					[18, 2.5]
				])
			}
		},
		{
			id: 'rail-hatch',
			type: 'line',
			source: SRC,
			'source-layer': 'transportation',
			minzoom: 14,
			filter: ['all', ['==', ['get', 'class'], 'rail'], notTunnel],
			paint: {
				'line-color': c.rail,
				'line-width': ramp([
					[14, 3],
					[18, 7]
				]),
				'line-dasharray': [0.2, 3]
			}
		},
		{
			id: 'boundary-country',
			type: 'line',
			source: SRC,
			'source-layer': 'boundary',
			filter: ['all', ['<=', ['get', 'admin_level'], 4], ['!=', ['get', 'maritime'], 1]],
			paint: {
				'line-color': c.boundary,
				'line-width': ramp([
					[3, 0.6],
					[10, 1.6]
				]),
				'line-dasharray': [3, 2]
			}
		},
		{
			id: 'label-water',
			type: 'symbol',
			source: SRC,
			'source-layer': 'water_name',
			filter: ['==', ['geometry-type'], 'Point'],
			layout: {
				'text-field': NAME,
				'text-font': FONT_ITALIC,
				'text-size': ramp([
					[8, 11],
					[14, 14]
				]),
				'text-letter-spacing': 0.08,
				'text-max-width': 6
			},
			paint: {
				'text-color': c['label-water'],
				'text-halo-color': c.water,
				'text-halo-width': 1
			}
		},
		{
			id: 'label-waterway',
			type: 'symbol',
			source: SRC,
			'source-layer': 'waterway',
			minzoom: 13,
			filter: ['match', ['get', 'class'], ['river', 'canal'], true, false],
			layout: {
				'text-field': NAME,
				'text-font': FONT_ITALIC,
				'text-size': 12,
				'symbol-placement': 'line',
				'symbol-spacing': 420,
				'text-letter-spacing': 0.06
			},
			paint: {
				'text-color': c['label-water'],
				'text-halo-color': c.water,
				'text-halo-width': 1.2
			}
		},
		{
			id: 'label-road',
			type: 'symbol',
			source: SRC,
			'source-layer': 'transportation_name',
			minzoom: 13.5,
			filter: [
				'match',
				['get', 'class'],
				['motorway', 'trunk', 'primary', 'secondary', 'tertiary', 'minor'],
				true,
				false
			],
			layout: {
				'text-field': NAME,
				'text-font': FONT_REGULAR,
				'text-size': ramp([
					[14, 10.5],
					[18, 14]
				]),
				'symbol-placement': 'line',
				'symbol-spacing': 360,
				'text-max-angle': 30,
				'text-padding': 4
			},
			paint: {
				'text-color': c.label,
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.6,
				'text-halo-blur': 0.4
			}
		},
		{
			id: 'label-park',
			type: 'symbol',
			source: SRC,
			'source-layer': 'poi',
			minzoom: 14,
			filter: ['==', ['get', 'class'], 'park'],
			layout: {
				'text-field': NAME,
				'text-font': FONT_ITALIC,
				'text-size': 11.5,
				'text-max-width': 8
			},
			paint: {
				'text-color': c['label-park'],
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.4
			}
		},
		{
			id: 'label-neighbourhood',
			type: 'symbol',
			source: SRC,
			'source-layer': 'place',
			minzoom: 12,
			maxzoom: 17,
			filter: [
				'match',
				['get', 'class'],
				['suburb', 'neighbourhood', 'quarter', 'hamlet'],
				true,
				false
			],
			layout: {
				'text-field': ['upcase', NAME],
				'text-font': FONT_BOLD,
				'text-size': ramp([
					[12, 9.5],
					[16, 11.5]
				]),
				'text-letter-spacing': 0.14,
				'text-max-width': 7,
				'text-padding': 6
			},
			paint: {
				'text-color': c.label,
				'text-opacity': 0.82,
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.4
			}
		},
		{
			id: 'label-village',
			type: 'symbol',
			source: SRC,
			'source-layer': 'place',
			minzoom: 9,
			maxzoom: 15,
			filter: ['match', ['get', 'class'], ['village', 'town'], true, false],
			layout: {
				'text-field': NAME,
				'text-font': FONT_BOLD,
				'text-size': ramp([
					[9, 11],
					[14, 15]
				]),
				'text-max-width': 8
			},
			paint: {
				'text-color': c['label-strong'],
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.6
			}
		},
		{
			id: 'label-city',
			type: 'symbol',
			source: SRC,
			'source-layer': 'place',
			maxzoom: 14,
			filter: ['==', ['get', 'class'], 'city'],
			layout: {
				'text-field': NAME,
				'text-font': FONT_BOLD,
				'text-size': ramp([
					[4, 11],
					[8, 15],
					[12, 19]
				]),
				'text-max-width': 8,
				'text-letter-spacing': 0.02
			},
			paint: {
				'text-color': c['label-strong'],
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.8
			}
		},
		{
			id: 'label-country',
			type: 'symbol',
			source: SRC,
			'source-layer': 'place',
			maxzoom: 7,
			filter: ['==', ['get', 'class'], 'country'],
			layout: {
				'text-field': NAME,
				'text-font': FONT_BOLD,
				'text-size': ramp([
					[2, 10],
					[6, 14]
				]),
				'text-transform': 'uppercase',
				'text-letter-spacing': 0.12,
				'text-max-width': 6
			},
			paint: {
				'text-color': c.label,
				'text-halo-color': c['label-halo'],
				'text-halo-width': 1.4
			}
		}
	];

	return {
		version: 8,
		name: `Hearth ${mode}`,
		metadata: { 'hearth:mode': mode },
		glyphs: ep.glyphs,
		sources: {
			[SRC]: { type: 'vector', url: ep.tilejson, attribution: ep.attribution }
		},
		layers
	};
}
