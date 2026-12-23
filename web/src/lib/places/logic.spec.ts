import { describe, expect, it } from 'vitest';
import type { Place } from '../api/types';
import { distanceM } from '../format/geo';
import { metersPerPixel } from '../map/geo-math';
import { member, NOW } from '../test/fixtures';
import {
	apiIcon,
	accessPointsLabel,
	audienceLine,
	audienceProblem,
	toggleMember,
	suggestionMeta,
	wifiErrorMessage,
	wifiLabel,
	discOutOfView,
	dwellBars,
	dwellSummary,
	editorQuery,
	exceedsSlop,
	formatCoords,
	formatRadius,
	hereCopy,
	membersHere,
	parseCoords,
	parseEditorParams,
	placeErrorMessage,
	placeIcon,
	radiusDisc,
	radiusLine,
	snapRadius,
	sortPlaces,
	summaryTitle,
	validatePlaceFields,
	zoomForRadius
} from './logic';

describe('place audience', () => {
	const members = [
		{ user: { id: 'a', display_name: 'Alice Smith' } },
		{ user: { id: 'b', display_name: 'Bob' } },
		{ user: { id: 'c', display_name: 'Cleo' } }
	];
	it('toggles members', () => {
		expect(toggleMember([], 'a')).toEqual(['a']);
		expect(toggleMember(['a', 'b'], 'a')).toEqual(['b']);
	});
	it('blocks a restricted place with nobody chosen', () => {
		expect(audienceProblem('some', [])).toMatch(/at least one/);
		expect(audienceProblem('some', ['a'])).toBeNull();
		expect(audienceProblem('all', [])).toBeNull();
	});
	it('describes who a place is for', () => {
		const some = (ids: string[]) => ({ audience: 'some' as const, member_ids: ids });
		expect(audienceLine({ audience: 'all', member_ids: [] }, members as never, 'a')).toBeNull();
		expect(audienceLine(some(['a', 'b']), members as never, 'b')).toBe('For You & Alice');
		expect(audienceLine(some(['c']), members as never, 'a')).toBe('For Cleo');
		expect(audienceLine(some(['x']), members as never, 'a')).toBe('For nobody');
		expect(audienceLine(some([]), members as never, 'a')).toBe('For nobody');
	});
});

describe('wifi anchors', () => {
	it('counts access points', () => {
		expect(accessPointsLabel(1)).toBe('1 access point');
		expect(accessPointsLabel(3)).toBe('3 access points');
	});
	it('names hidden networks', () => {
		expect(wifiLabel('Home')).toBe('Home');
		expect(wifiLabel('  ')).toBe('Unnamed network');
		expect(wifiLabel(null)).toBe('Unnamed network');
	});
	it('describes a suggestion', () => {
		expect(suggestionMeta({ points: 1, last_seen: NOW }, NOW, 'UTC')).toMatch(
			/^Seen once · last \d\d:\d\d$/
		);
		expect(suggestionMeta({ points: 14, access_points: 3, last_seen: NOW }, NOW, 'UTC')).toMatch(
			/^Seen 14 times · 3 access points · last /
		);
		expect(suggestionMeta({ points: 14, last_seen: NOW - 3 * 86400 }, NOW, 'UTC')).toMatch(
			/^Seen 14 times · last \w{3} \d\d:\d\d$/
		);
	});
	it('maps errors', () => {
		expect(wifiErrorMessage(0)).toMatch(/reach the server/);
		expect(wifiErrorMessage(403)).toMatch(/Something went wrong/);
		expect(wifiErrorMessage(400)).toMatch(/no longer available/);
		expect(wifiErrorMessage(500)).toMatch(/went wrong/);
	});
});

const place = (id: string, name: string, lat: number, lon: number, r = 100): Place => ({
	id,
	family_id: 'f',
	name,
	lat,
	lon,
	radius_m: r,
	icon: 'home',
	created_at: 1,
	audience: 'all',
	member_ids: []
});

describe('radius', () => {
	it('snaps to the 25 m grid and clamps to 50–1000', () => {
		expect(snapRadius(100)).toBe(100);
		expect(snapRadius(112)).toBe(100);
		expect(snapRadius(113)).toBe(125);
		expect(snapRadius(10)).toBe(50);
		expect(snapRadius(5000)).toBe(1000);
		expect(snapRadius(NaN)).toBe(100);
	});
	it('formats metres and kilometres', () => {
		expect(formatRadius(150)).toBe('150 m');
		expect(formatRadius(1000)).toBe('1 km');
		expect(formatRadius(1250)).toBe('1.3 km');
	});
});

describe('validatePlaceFields', () => {
	const ok = { name: 'Home', lat: 52.37, lon: 4.89, radius: 100 };
	it('accepts a good place', () => expect(validatePlaceFields(ok)).toEqual({}));
	it('requires a name of at most 60 characters', () => {
		expect(validatePlaceFields({ ...ok, name: '   ' }).name).toMatch(/name/i);
		expect(validatePlaceFields({ ...ok, name: 'x'.repeat(61) }).name).toMatch(/60/);
		expect(validatePlaceFields({ ...ok, name: 'x'.repeat(60) }).name).toBeUndefined();
	});
	it('checks the radius range and coordinates', () => {
		expect(validatePlaceFields({ ...ok, radius: 49 }).radius).toBeDefined();
		expect(validatePlaceFields({ ...ok, radius: 1001 }).radius).toBeDefined();
		expect(validatePlaceFields({ ...ok, radius: 50 }).radius).toBeUndefined();
		expect(validatePlaceFields({ ...ok, lat: 91 }).coords).toBeDefined();
		expect(validatePlaceFields({ ...ok, lon: NaN }).coords).toBeDefined();
	});
});

describe('placeErrorMessage', () => {
	it('maps statuses to copy', () => {
		expect(placeErrorMessage(0)).toMatch(/Can’t reach/);
		expect(placeErrorMessage(403)).toMatch(/Something went wrong/);
		expect(placeErrorMessage(404)).toMatch(/no longer/);
		expect(placeErrorMessage(400, 'radius_m must be 50-1000')).toBe('Radius_m must be 50-1000');
		expect(placeErrorMessage(400)).toMatch(/Check/);
		expect(placeErrorMessage(500)).toMatch(/server/);
	});
});

describe('coordinates', () => {
	it('formats with hemispheres', () => {
		expect(formatCoords(52.3702, 4.8952)).toBe('52.3702° N, 4.8952° E');
		expect(formatCoords(-33.8688, -70.5)).toBe('33.8688° S, 70.5000° W');
	});
	it('parses decimals, hemispheres and rejects junk', () => {
		expect(parseCoords('52.3702, 4.8952')).toEqual({ lat: 52.3702, lon: 4.8952 });
		expect(parseCoords('52.37 4.89')).toEqual({ lat: 52.37, lon: 4.89 });
		expect(parseCoords('33.9° S, 70.5° W')).toEqual({ lat: -33.9, lon: -70.5 });
		expect(parseCoords('95, 4')).toBeNull();
		expect(parseCoords('hello')).toBeNull();
		expect(parseCoords('')).toBeNull();
	});
});

describe('editor params', () => {
	it('reads id or a coordinate pair', () => {
		expect(parseEditorParams('?id=p1')).toEqual({ id: 'p1', lat: null, lon: null });
		expect(parseEditorParams('?lat=52.1&lon=4.2')).toEqual({ id: null, lat: 52.1, lon: 4.2 });
		expect(parseEditorParams('?lat=52.1')).toEqual({ id: null, lat: null, lon: null });
		expect(parseEditorParams('?lat=999&lon=1')).toEqual({ id: null, lat: null, lon: null });
		expect(parseEditorParams('')).toEqual({ id: null, lat: null, lon: null });
	});
	it('builds the query', () => {
		expect(editorQuery({})).toBe('');
		expect(editorQuery({ id: 'p1' })).toBe('?id=p1');
		expect(editorQuery({ lat: 52.37, lon: 4.89 })).toBe('?lat=52.370000&lon=4.890000');
	});
});

describe('long press', () => {
	it('cancels beyond the slop radius only', () => {
		expect(exceedsSlop(3, 4)).toBe(false);
		expect(exceedsSlop(10, 0)).toBe(false);
		expect(exceedsSlop(8, 8)).toBe(true);
	});
});

describe('radius disc geometry', () => {
	it('is a closed ring whose vertices sit at the radius from the centre', () => {
		const lat = 52.37;
		const lon = 4.89;
		for (const r of [50, 100, 1000]) {
			const ring = radiusDisc(lat, lon, r).features[0].geometry.coordinates[0];
			expect(ring[0]).toEqual(ring[ring.length - 1]);
			expect(ring.length).toBe(65);
			for (const [x, y] of ring) {
				const d = distanceM({ lat, lon }, { lat: y, lon: x });
				expect(Math.abs(d - r) / r).toBeLessThan(0.01);
			}
		}
	});
	it('scales with the radius', () => {
		const w = (r: number) => {
			const ring = radiusDisc(10, 10, r).features[0].geometry.coordinates[0];
			return Math.max(...ring.map((p) => p[0])) - Math.min(...ring.map((p) => p[0]));
		};
		expect(w(200) / w(100)).toBeCloseTo(2, 5);
	});
});

describe('zoomForRadius / discOutOfView', () => {
	it('makes the disc span about the wanted share of the view', () => {
		const z = zoomForRadius(150, 52.37, 280);
		const px = (2 * 150) / metersPerPixel(52.37, z);
		expect(px / 280).toBeGreaterThan(0.45);
		expect(px / 280).toBeLessThan(0.65);
	});
	it('zooms out for bigger radii and clamps', () => {
		expect(zoomForRadius(1000, 52, 280)).toBeLessThan(zoomForRadius(50, 52, 280));
		expect(zoomForRadius(1, 52, 280)).toBe(18);
		expect(zoomForRadius(1e6, 52, 280)).toBe(11);
	});
	it('flags specks and overflows', () => {
		expect(discOutOfView(100, 52, 12, 280)).toBe(true);
		expect(discOutOfView(1000, 52, 17, 280)).toBe(true);
		expect(discOutOfView(150, 52, zoomForRadius(150, 52, 280), 280)).toBe(false);
	});
});

describe('sortPlaces', () => {
	const home = place('h', 'Home', 52.375, 4.884);
	const school = place('s', 'School', 52.349, 4.86);
	const club = place('c', 'Club', 52.4, 4.9);
	it('orders closest first from the viewer', () => {
		const rows = sortPlaces([school, club, home], { lat: 52.3751, lon: 4.8841 });
		expect(rows.map((r) => r.place.id)).toEqual(['h', 'c', 's']);
		expect(rows[0].distanceM).toBeLessThan(20);
	});
	it('falls back to name order without a viewer', () => {
		const rows = sortPlaces([school, home, club], null);
		expect(rows.map((r) => r.place.name)).toEqual(['Club', 'Home', 'School']);
		expect(rows.every((r) => r.distanceM === null)).toBe(true);
	});
	it('breaks equal distances by name', () => {
		const a = place('a', 'Beta', 52, 4);
		const b = place('b', 'Alpha', 52, 4);
		expect(sortPlaces([a, b], { lat: 52.1, lon: 4 }).map((r) => r.place.name)).toEqual([
			'Alpha',
			'Beta'
		]);
	});
});

describe('copy', () => {
	it('radius line', () => {
		expect(radiusLine(150, 2100)).toBe('150 m radius · 2.1 km away');
		expect(radiusLine(150, null)).toBe('150 m radius');
		expect(radiusLine(150, 40)).toBe('150 m radius · you are here');
		expect(radiusLine(100, 800)).toBe('100 m radius · 800 m away');
	});
	it('summary title pluralises', () => {
		expect(summaryTitle(1)).toBe('1 family place');
		expect(summaryTitle(4)).toBe('4 family places');
	});
	it('apiIcon keeps the six picker icons and maps the rest to pin', () => {
		expect(apiIcon('star')).toBe('star');
		expect(apiIcon('gym')).toBe('gym');
		expect(apiIcon('pin')).toBe('pin');
		expect(apiIcon('rocket')).toBe('pin');
	});
	it('placeIcon falls back to the pin', () => {
		expect(placeIcon('star')).toBe('star');
		expect(placeIcon('home')).toBe('home');
		expect(placeIcon('pin')).toBe('pin');
		expect(placeIcon('rocket')).toBe('pin');
		expect(placeIcon(undefined)).toBe('pin');
	});
});

describe('here now', () => {
	const at = (id: string, name: string, since: number | null, over = {}) =>
		member(
			{
				user: { ...member().user, id, display_name: name },
				current_place: { id: 'h', name: 'Home' },
				stationary_since: since,
				...over
			},
			{}
		);
	const bram = at('b', 'Bram Van Der Berg', NOW - 3600);
	const clara = at('c', 'Clara Van Der Berg', NOW - 7200);

	it('filters by place and hides paused members', () => {
		const away = member({ current_place: { id: 'x', name: 'X' } });
		const paused = at('p', 'Pia', NOW, { sharing_paused: true });
		expect(membersHere('h', [bram, away, paused, clara]).map((m) => m.user.id)).toEqual(['b', 'c']);
	});
	it('empty', () => expect(hereCopy([], null, NOW, 'UTC')).toBe('No one here right now'));
	it('one person', () => {
		expect(hereCopy([bram], null, NOW, 'UTC')).toMatch(/^Bram is here since \d\d:\d\d$/);
	});
	it('two people use the earliest arrival', () => {
		const text = hereCopy([bram, clara], null, NOW, 'UTC');
		expect(text).toMatch(/^Bram & Clara are here since \d\d:\d\d$/);
		const t = new Date((NOW - 7200) * 1000);
		const hh = String(t.getUTCHours()).padStart(2, '0');
		const mm = String(t.getUTCMinutes()).padStart(2, '0');
		expect(text.endsWith(`${hh}:${mm}`)).toBe(true);
	});
	it('three people, and "You" first', () => {
		const dan = at('d', 'Dan', NOW - 100);
		expect(hereCopy([bram, clara, dan], null, NOW, 'UTC')).toMatch(/^Bram, Clara & Dan are here/);
		const me = at('me', 'Lucas Van Der Berg', NOW - 100);
		expect(hereCopy([bram, me], 'me', NOW, 'UTC')).toMatch(/^You & Bram are here/);
		expect(hereCopy([me], 'me', NOW, 'UTC')).toMatch(/^You are here/);
	});
	it('omits the time when unknown', () => {
		expect(hereCopy([at('z', 'Zed', null)], null, NOW)).toBe('Zed is here');
	});
});

describe('dwell', () => {
	const stats = [
		{ user_id: 'a', display_name: 'Alice Van Der Berg', dwell: 6 * 3600 + 12 * 60 },
		{ user_id: 'b', display_name: 'Bram', dwell: 4 * 3600 + 5 * 60 },
		{ user_id: 'c', display_name: 'Clara', dwell: 20 },
		{ user_id: 'd', display_name: 'Dan', dwell: 0 }
	];
	it('keeps people with at least a minute, longest first, relative to the max', () => {
		const bars = dwellBars(stats);
		expect(bars.map((b) => b.name)).toEqual(['Alice', 'Bram']);
		expect(bars[0].pct).toBe(100);
		expect(bars[1].pct).toBe(66);
		expect(bars[0].label).toBe('6 h 12 m');
	});
	it('never draws an invisible bar', () => {
		const bars = dwellBars([
			{ user_id: 'a', display_name: 'A', dwell: 36000 },
			{ user_id: 'b', display_name: 'B', dwell: 60 }
		]);
		expect(bars[1].pct).toBe(6);
	});
	it('summarises', () => {
		expect(dwellSummary(dwellBars(stats))).toBe('Alice 6 h 12 m · Bram 4 h 05 m');
		expect(dwellSummary([])).toBe('No visits yet today');
	});
});
