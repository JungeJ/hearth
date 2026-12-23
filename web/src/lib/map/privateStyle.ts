// The Hearth map style for the private map: the Protomaps basemap schema (v4 tiles, served by the
// Hearth server from the owner's PMTiles file). Layers come from @protomaps/basemaps
// with custom light/dark flavors whose colours are the Hearth map tokens, so the private map looks
// like the online one (style.ts, OpenMapTiles schema). Everything is same-origin: no sprite, no
// POI icons, glyphs from /map/private/fonts.
import { layers, type Flavor } from '@protomaps/basemaps';
import type { LayerSpecification, StyleSpecification } from 'maplibre-gl';
import { PRIVATE_ATTRIBUTION_HTML, PRIVATE_GLYPHS_PATH, PRIVATE_TILEJSON_PATH } from './config';
import { mapColors, type MapMode } from './style';

export const PRIVATE_SOURCE = 'protomaps';
/** Glyph stacks the server has (Noto Sans Regular / Medium / Italic). */
export const PRIVATE_FONTS = ['Noto Sans Regular', 'Noto Sans Medium', 'Noto Sans Italic'];

/** Hearth tokens → Protomaps flavor (every colour the flavor asks for comes from the token set). */
export function hearthFlavor(mode: MapMode): Flavor {
	const c = mapColors(mode);
	return {
		background: c.land,
		earth: c.land,
		park_a: c.park,
		park_b: c.park,
		hospital: c['landuse-commercial'],
		industrial: c['landuse-commercial'],
		school: c['landuse-residential'],
		wood_a: c.wood,
		wood_b: c.wood,
		pedestrian: c['landuse-residential'],
		scrub_a: c.grass,
		scrub_b: c.grass,
		glacier: c.land,
		sand: c.sand,
		beach: c.sand,
		aerodrome: c['landuse-commercial'],
		runway: c['road-major'],
		water: c.water,
		zoo: c.park,
		military: c['landuse-commercial'],

		tunnel_other_casing: c['road-casing'],
		tunnel_minor_casing: c['road-casing'],
		tunnel_link_casing: c['road-casing'],
		tunnel_major_casing: c['road-casing'],
		tunnel_highway_casing: c['road-highway-casing'],
		tunnel_other: c.path,
		tunnel_minor: c.path,
		tunnel_link: c.path,
		tunnel_major: c.path,
		tunnel_highway: c.path,

		pier: c.path,
		buildings: c.building,

		minor_service_casing: c['road-casing'],
		minor_casing: c['road-casing'],
		link_casing: c['road-casing'],
		major_casing_late: c['road-casing'],
		highway_casing_late: c['road-highway-casing'],
		other: c.path,
		minor_service: c['road-minor'],
		minor_a: c['road-minor'],
		minor_b: c['road-minor'],
		link: c['road-major'],
		major_casing_early: c['road-casing'],
		major: c['road-major'],
		highway_casing_early: c['road-highway-casing'],
		highway: c['road-highway'],

		railway: c.rail,
		boundaries: c.boundary,

		bridges_other_casing: c['road-casing'],
		bridges_minor_casing: c['road-casing'],
		bridges_link_casing: c['road-casing'],
		bridges_major_casing: c['road-casing'],
		bridges_highway_casing: c['road-highway-casing'],
		bridges_other: c.path,
		bridges_minor: c['road-minor'],
		bridges_link: c['road-major'],
		bridges_major: c['road-major'],
		bridges_highway: c['road-highway'],

		roads_label_minor: c.label,
		roads_label_minor_halo: c['label-halo'],
		roads_label_major: c.label,
		roads_label_major_halo: c['label-halo'],
		ocean_label: c['label-water'],
		subplace_label: c.label,
		subplace_label_halo: c['label-halo'],
		city_label: c['label-strong'],
		city_label_halo: c['label-halo'],
		state_label: c.label,
		state_label_halo: c['label-halo'],
		country_label: c.label,

		address_label: c.label,
		address_label_halo: c['label-halo'],

		// POI layers are dropped (no sprite), but the generator reads the palette.
		pois: {
			blue: c['label-water'],
			green: c['label-park'],
			lapis: c.label,
			pink: c.label,
			red: c.label,
			slategray: c.label,
			tangerine: c.label,
			turquoise: c['label-water']
		},
		landcover: {
			grassland: c.grass,
			barren: c.sand,
			urban_area: c['landuse-residential'],
			farmland: c.grass,
			glacier: c.land,
			scrub: c.grass,
			forest: c.wood
		}
	};
}

const DEVANAGARI = 'Noto Sans Devanagari Regular v1';

/**
 * Protomaps layers without anything that needs a sprite or a glyph stack the server lacks: oneway
 * arrows, road shields and POIs are dropped, the place dots lose their icon, and the Devanagari
 * stack falls back to Noto Sans Regular.
 */
export function hearthLayers(mode: MapMode): LayerSpecification[] {
	const raw = layers(PRIVATE_SOURCE, hearthFlavor(mode), { lang: 'nl' });
	const out: LayerSpecification[] = [];
	for (const l of raw) {
		if (l.type === 'symbol' && l.layout) {
			const keys = Object.keys(l.layout).filter((k) => k.startsWith('icon-'));
			if (keys.length) {
				if (!('text-field' in l.layout) || ['roads_shields', 'pois'].includes(l.id)) continue;
				const layout: Record<string, unknown> = { ...l.layout };
				for (const k of keys) delete layout[k];
				out.push({ ...l, layout });
				continue;
			}
		}
		out.push(l);
	}
	return JSON.parse(
		JSON.stringify(out).split(DEVANAGARI).join('Noto Sans Regular')
	) as LayerSpecification[];
}

export function privateStyle(
	mode: MapMode,
	origin: string = typeof location === 'undefined' ? '' : location.origin
): StyleSpecification {
	return {
		version: 8,
		name: `Hearth private ${mode}`,
		metadata: { 'hearth:mode': mode },
		glyphs: `${origin}${PRIVATE_GLYPHS_PATH}`,
		sources: {
			[PRIVATE_SOURCE]: {
				type: 'vector',
				url: `${origin}${PRIVATE_TILEJSON_PATH}`,
				attribution: PRIVATE_ATTRIBUTION_HTML
			}
		},
		layers: hearthLayers(mode)
	};
}
