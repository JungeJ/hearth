import { validateStyleMin } from '@maplibre/maplibre-gl-style-spec';
import { describe, expect, it } from 'vitest';
import tokens from '../design/tokens.json';
import { MAP_GLYPHS_URL, MAP_TILEJSON_URL } from './config';
import { hearthStyle, mapColors, type MapMode } from './style';

describe.each<MapMode>(['light', 'dark'])('hearthStyle(%s)', (mode) => {
	const style = hearthStyle(mode);

	it('passes the MapLibre style-spec validator', () => {
		const errors = validateStyleMin(style as Parameters<typeof validateStyleMin>[0]);
		expect(errors.map((e) => e.message)).toEqual([]);
	});

	it('uses OpenFreeMap tiles + glyphs with attribution', () => {
		const src = style.sources.omt as { type: string; url: string; attribution: string };
		expect(src.type).toBe('vector');
		expect(src.url).toBe(MAP_TILEJSON_URL);
		expect(style.glyphs).toBe(MAP_GLYPHS_URL);
		expect(src.attribution).toMatch(/OpenStreetMap/);
		expect(src.attribution).toMatch(/OpenMapTiles/);
	});

	it('has unique ids, a background first and labels on top', () => {
		const ids = style.layers.map((l) => l.id);
		expect(new Set(ids).size).toBe(ids.length);
		expect(style.layers[0].type).toBe('background');
		const firstSymbol = style.layers.findIndex((l) => l.type === 'symbol');
		expect(firstSymbol).toBeGreaterThan(0);
		expect(style.layers.slice(firstSymbol).every((l) => l.type === 'symbol')).toBe(true);
	});

	it('paints only with the token palette for this mode', () => {
		const palette = new Set(Object.values(mapColors(mode)).map((c) => c.toLowerCase()));
		const colours = JSON.stringify(style.layers).match(/#[0-9a-fA-F]{3,8}\b/g) ?? [];
		expect(colours.length).toBeGreaterThan(10);
		for (const c of colours) expect(palette).toContain(c.toLowerCase());
	});
});

describe('map palette', () => {
	it('light and dark differ and every token has both modes', () => {
		for (const [k, v] of Object.entries(tokens.map)) {
			expect(v.light, k).toMatch(/^#[0-9A-Fa-f]{6}$/);
			expect(v.dark, k).toMatch(/^#[0-9A-Fa-f]{6}$/);
		}
		expect(hearthStyle('light')).not.toEqual(hearthStyle('dark'));
	});
});
