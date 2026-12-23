import { validateStyleMin } from '@maplibre/maplibre-gl-style-spec';
import { describe, expect, it } from 'vitest';
import { PRIVATE_FONTS, PRIVATE_SOURCE, hearthFlavor, privateStyle } from './privateStyle';
import { hearthStyle, mapColors, type MapMode } from './style';
import { styleFor } from './styles';

const origin = 'https://hearth.example.org';

/** Every string value anywhere in a JSON structure. */
function strings(v: unknown, out: string[] = []): string[] {
	if (typeof v === 'string') out.push(v);
	else if (Array.isArray(v)) v.forEach((x) => strings(x, out));
	else if (v && typeof v === 'object') Object.values(v).forEach((x) => strings(x, out));
	return out;
}

describe.each<MapMode>(['light', 'dark'])('privateStyle(%s)', (mode) => {
	const style = privateStyle(mode, origin);

	it('passes the MapLibre style-spec validator', () => {
		const errors = validateStyleMin(style as Parameters<typeof validateStyleMin>[0]);
		expect(errors.map((e) => e.message)).toEqual([]);
	});

	it('uses the same-origin tilejson and glyphs, attribution, no sprite', () => {
		const src = style.sources[PRIVATE_SOURCE] as { type: string; url: string; attribution: string };
		expect(src.type).toBe('vector');
		expect(src.url).toBe(`${origin}/map/private/tiles.json`);
		expect(style.glyphs).toBe(`${origin}/map/private/fonts/{fontstack}/{range}.pbf`);
		expect(style.sprite).toBeUndefined();
		expect(src.attribution).toMatch(/OpenStreetMap contributors/);
		expect(src.attribution).toMatch(/Protomaps/);
		expect(Object.keys(style.sources)).toEqual([PRIVATE_SOURCE]);
	});

	it('references no host but the origin (attribution links aside)', () => {
		const urls = strings({ ...style, sources: undefined }).flatMap(
			(s) => s.match(/https?:\/\/[^\s"']+/g) ?? []
		);
		for (const u of urls) expect(u.startsWith(origin + '/'), u).toBe(true);
		const srcUrls = strings((style.sources[PRIVATE_SOURCE] as { url: string }).url);
		expect(srcUrls.every((u) => u.startsWith(origin))).toBe(true);
		expect(JSON.stringify(style)).not.toMatch(
			/openfreemap|protomaps\.github\.io|build\.protomaps/i
		);
	});

	it('only uses glyph stacks the server has and no icons', () => {
		const fonts = new Set<string>();
		for (const l of style.layers) {
			expect(l.type === 'symbol' && l.layout ? Object.keys(l.layout) : []).not.toContain(
				'icon-image'
			);
			for (const s of strings((l as { layout?: unknown }).layout ?? {})) {
				if (/^Noto Sans/.test(s)) fonts.add(s);
			}
		}
		expect(fonts.size).toBeGreaterThan(0);
		for (const f of fonts) expect(PRIVATE_FONTS).toContain(f);
	});

	it('has unique ids, Dutch labels and the Hearth palette', () => {
		const ids = style.layers.map((l) => l.id);
		expect(new Set(ids).size).toBe(ids.length);
		expect(ids).toContain('water');
		expect(ids).toContain('buildings');
		expect(ids).not.toContain('pois');
		expect(JSON.stringify(style.layers)).toContain('name:nl');
		const palette = new Set(Object.values(mapColors(mode)).map((c) => c.toLowerCase()));
		const colours = JSON.stringify(style.layers).match(/#[0-9a-fA-F]{3,8}\b/g) ?? [];
		expect(colours.length).toBeGreaterThan(10);
		for (const c of colours) expect(palette).toContain(c.toLowerCase());
		expect(JSON.stringify(style.layers)).not.toMatch(/rgba?\(/);
	});

	it('paints water and land with the Hearth tokens', () => {
		const c = mapColors(mode);
		const f = hearthFlavor(mode);
		expect(f.water).toBe(c.water);
		expect(f.earth).toBe(c.land);
		expect(style.layers[0]).toMatchObject({
			type: 'background',
			paint: { 'background-color': c.land }
		});
		expect(style.layers.find((l) => l.id === 'water')).toMatchObject({
			paint: { 'fill-color': c.water }
		});
	});
});

describe('styleFor', () => {
	it('picks the schema per source', () => {
		expect(styleFor('light', 'online')).toEqual(hearthStyle('light'));
		expect(styleFor('dark', 'private', origin)).toEqual(privateStyle('dark', origin));
		expect(Object.keys(styleFor('light', 'online').sources)).toEqual(['omt']);
	});
	it('light and dark private styles differ', () => {
		expect(privateStyle('light', origin)).not.toEqual(privateStyle('dark', origin));
	});
});
