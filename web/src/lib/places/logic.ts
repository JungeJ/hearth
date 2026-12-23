// Pure logic for the Places list and the geofence editor.
// No DOM, no network — unit-tested in logic.spec.ts.
import type { Member, Place } from '../api/types';
import { formatDuration, formatSince } from '../format/age';
import { distanceM, formatDistance, type LatLon } from '../format/geo';
import { circlePolygon, metersPerPixel } from '../map/geo-math';
import type { IconName } from '../ui/icons';

/** Mirrors server/internal/api/handlers_family.go (validatePlace). */
export const NAME_MAX = 60;
export const RADIUS_MIN = 50;
export const RADIUS_MAX = 1000;
export const RADIUS_STEP = 25;
export const RADIUS_DEFAULT = 100;

export const PLACE_ICONS = [
	{ id: 'home', label: 'Home' },
	{ id: 'school', label: 'School' },
	{ id: 'work', label: 'Work' },
	{ id: 'gym', label: 'Gym' },
	{ id: 'shop', label: 'Shop' },
	{ id: 'star', label: 'Favourite' }
] as const satisfies readonly { id: IconName; label: string }[];

export type PlaceIconId = (typeof PLACE_ICONS)[number]['id'];

const KNOWN = new Set<string>([...PLACE_ICONS.map((i) => i.id), 'pin']);

/** Icon to draw for a stored place icon (unknown values and legacy "pin" fall back to the pin). */
export function placeIcon(icon: string | undefined | null): IconName {
	return icon && KNOWN.has(icon) ? (icon as IconName) : 'pin';
}

/** Icon value the API accepts for a stored one (anything unknown is saved as the generic pin). */
export function apiIcon(icon: string): PlaceIconId | 'pin' {
	return PLACE_ICONS.some((i) => i.id === icon) ? (icon as PlaceIconId) : 'pin';
}

/** Snap to the slider grid and clamp to the allowed range. */
export function snapRadius(r: number): number {
	if (!Number.isFinite(r)) return RADIUS_DEFAULT;
	const snapped = Math.round(r / RADIUS_STEP) * RADIUS_STEP;
	return Math.min(RADIUS_MAX, Math.max(RADIUS_MIN, snapped));
}

/** "150 m", "1 km", "1.2 km" — the slider badge and card pill. */
export function formatRadius(m: number): string {
	if (m < 1000) return `${Math.round(m)} m`;
	const km = m / 1000;
	return Number.isInteger(km) ? `${km} km` : `${km.toFixed(1)} km`;
}

export type PlaceFields = { name: string; lat: number; lon: number; radius: number };
export type PlaceErrors = Partial<Record<'name' | 'radius' | 'coords', string>>;

export function validatePlaceFields(f: PlaceFields): PlaceErrors {
	const e: PlaceErrors = {};
	const name = f.name.trim();
	if (!name) e.name = 'Give the place a name, like “Home” or “School”.';
	else if (name.length > NAME_MAX) e.name = `Use at most ${NAME_MAX} characters.`;
	if (!Number.isFinite(f.radius) || f.radius < RADIUS_MIN || f.radius > RADIUS_MAX)
		e.radius = `Choose a radius between ${RADIUS_MIN} m and ${formatRadius(RADIUS_MAX)}.`;
	if (
		!Number.isFinite(f.lat) ||
		!Number.isFinite(f.lon) ||
		Math.abs(f.lat) > 90 ||
		Math.abs(f.lon) > 180
	)
		e.coords = 'Those coordinates are outside the map.';
	return e;
}

/** User-facing message for a failed save/delete (status 0 = network failure). */
export function placeErrorMessage(status: number, serverMessage?: string | null): string {
	if (status === 0) return 'Can’t reach the server — nothing was saved. Try again.';
	if (status === 404) return 'That place no longer exists.';
	if (status === 400)
		return serverMessage ? capitalise(serverMessage) : 'Check the details and try again.';
	return 'Something went wrong on the server. Try again in a moment.';
}

const capitalise = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) : s);

// ---------------------------------------------------------------- who the place is for

export type Audience = 'all' | 'some';

/** Add the member when absent, remove when present (stable order of selection). */
export function toggleMember(ids: string[], id: string): string[] {
	return ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id];
}

/** A restricted place with nobody chosen applies to no one: the editor blocks saving it. */
export function audienceProblem(audience: Audience, ids: string[]): string | null {
	return audience === 'some' && ids.length === 0
		? 'Choose at least one person, or pick Everyone.'
		: null;
}

/** "For Alice & Bob" for a restricted place, null for everyone. Unknown ids (left the family) are skipped. */
export function audienceLine(
	place: Pick<Place, 'audience' | 'member_ids'>,
	members: Pick<Member, 'user'>[],
	selfId: string | null
): string | null {
	if (place.audience !== 'some') return null;
	const names = place.member_ids
		.map((id) => members.find((m) => m.user.id === id))
		.filter((m): m is Pick<Member, 'user'> => !!m)
		.map((m) => (m.user.id === selfId ? 'You' : firstName(m.user.display_name)))
		.sort((a, b) => (a === 'You' ? -1 : b === 'You' ? 1 : 0));
	return names.length ? `For ${joinNames(names)}` : 'For nobody';
}

// ---------------------------------------------------------------- Wi-Fi anchors

/** Network name for display; hidden or empty SSIDs get a neutral name. */
export function wifiLabel(label: string | null | undefined): string {
	const t = (label ?? '').trim();
	return t || 'Unnamed network';
}

/** "1 access point" / "3 access points" (one network name can cover several routers or bands). */
export function accessPointsLabel(n: number): string {
	return n === 1 ? '1 access point' : `${n} access points`;
}

/** "Seen 14 times · 3 access points · last 08:12" under a suggestion. */
export function suggestionMeta(
	s: { points: number; last_seen: number; access_points?: number },
	nowSec: number,
	timeZone?: string
): string {
	const times = s.points === 1 ? 'Seen once' : `Seen ${s.points} times`;
	const aps =
		s.access_points && s.access_points > 1 ? ` · ${accessPointsLabel(s.access_points)}` : '';
	return `${times}${aps} · last ${formatSince(s.last_seen, nowSec, timeZone)}`;
}

export function wifiErrorMessage(status: number): string {
	if (status === 0) return 'Can’t reach the server — nothing was changed. Try again.';
	if (status === 404 || status === 400)
		return 'That network is no longer available. Reopen this place and try again.';
	return 'Something went wrong on the server. Try again in a moment.';
}

/** "52.3702° N, 4.8952° E" in 4 decimals (~10 m). */
export function formatCoords(lat: number, lon: number): string {
	const a = Math.abs(lat).toFixed(4);
	const o = Math.abs(lon).toFixed(4);
	return `${a}° ${lat < 0 ? 'S' : 'N'}, ${o}° ${lon < 0 ? 'W' : 'E'}`;
}

/** Parse "52.3702, 4.8952", "52.37 N 4.89 E" or "52.3702° N, 4.8952° W"; null if not a coordinate. */
export function parseCoords(text: string): { lat: number; lon: number } | null {
	const t = text.trim();
	if (!t) return null;
	const re = /^(-?\d+(?:\.\d+)?)\s*°?\s*([NSns])?\s*[,;\s]\s*(-?\d+(?:\.\d+)?)\s*°?\s*([EWew])?$/;
	const m = re.exec(t);
	if (!m) return null;
	let lat = Number(m[1]);
	let lon = Number(m[3]);
	if (m[2]?.toUpperCase() === 'S') lat = -Math.abs(lat);
	if (m[4]?.toUpperCase() === 'W') lon = -Math.abs(lon);
	if (Math.abs(lat) > 90 || Math.abs(lon) > 180) return null;
	return { lat, lon };
}

/** Editor URL parameters: `?id=<place>` to edit, or `?lat=&lon=` to create at a point. */
export type EditorParams = { id: string | null; lat: number | null; lon: number | null };

export function parseEditorParams(search: string): EditorParams {
	const q = new URLSearchParams(search);
	const num = (k: string) => {
		const v = q.get(k);
		if (v === null || v.trim() === '') return null;
		const n = Number(v);
		return Number.isFinite(n) ? n : null;
	};
	const lat = num('lat');
	const lon = num('lon');
	const ok = lat !== null && lon !== null && Math.abs(lat) <= 90 && Math.abs(lon) <= 180;
	return { id: q.get('id') || null, lat: ok ? lat : null, lon: ok ? lon : null };
}

/** `/places/edit?...` target for a long press (6 decimals ≈ 10 cm — more than a phone can resolve). */
export function editorQuery(p: { id?: string; lat?: number; lon?: number }): string {
	const q = new URLSearchParams();
	if (p.id) q.set('id', p.id);
	else if (p.lat !== undefined && p.lon !== undefined) {
		q.set('lat', p.lat.toFixed(6));
		q.set('lon', p.lon.toFixed(6));
	}
	const s = q.toString();
	return s ? `?${s}` : '';
}

/** A long press is cancelled once the pointer drifts further than this many px. */
export const LONG_PRESS_MS = 550;
export const LONG_PRESS_SLOP_PX = 10;
export const exceedsSlop = (dx: number, dy: number, slop = LONG_PRESS_SLOP_PX) =>
	dx * dx + dy * dy > slop * slop;

// ------------------------------------------------------------------------------ map geometry

/** GeoJSON for the live radius disc in the editor. */
export function radiusDisc(lat: number, lon: number, radiusM: number) {
	return {
		type: 'FeatureCollection' as const,
		features: [
			{
				type: 'Feature' as const,
				properties: {},
				geometry: { type: 'Polygon' as const, coordinates: [circlePolygon(lon, lat, radiusM, 64)] }
			}
		]
	};
}

/**
 * Zoom at which a disc of `radiusM` spans `fill` (0–1) of the shorter side of the map view, so the
 * whole geofence is visible without being a speck. Clamped to a sensible street-level range.
 */
export function zoomForRadius(
	radiusM: number,
	lat: number,
	viewMinPx: number,
	fill = 0.55
): number {
	const wantMpp = (2 * radiusM) / (viewMinPx * fill);
	const z = Math.log2((40075016.686 * Math.cos((lat * Math.PI) / 180)) / (512 * wantMpp));
	return Math.min(18, Math.max(11, Math.round(z * 10) / 10));
}

/** Whether the disc at the current zoom is too small or too large for the view (needs re-zoom). */
export function discOutOfView(radiusM: number, lat: number, zoom: number, viewMinPx: number) {
	const diameterPx = (2 * radiusM) / metersPerPixel(lat, zoom);
	return diameterPx < viewMinPx * 0.28 || diameterPx > viewMinPx * 0.85;
}

// ------------------------------------------------------------------------------ list

export type PlaceRow = {
	place: Place;
	/** Metres from the viewer, or null when the viewer has no location. */
	distanceM: number | null;
};

/** Closest first; without a viewer location (or for ties) alphabetical by name. */
export function sortPlaces(places: Place[], viewer: LatLon | null): PlaceRow[] {
	const rows = places.map((place) => ({
		place,
		distanceM: viewer ? distanceM(viewer, place) : null
	}));
	return rows.sort((a, b) => {
		if (a.distanceM !== null && b.distanceM !== null && a.distanceM !== b.distanceM)
			return a.distanceM - b.distanceM;
		return a.place.name.localeCompare(b.place.name, undefined, { sensitivity: 'base' });
	});
}

/** "150 m radius · 2.1 km away" ("· you are here" inside the fence). */
export function radiusLine(radiusM: number, dist: number | null): string {
	const r = `${formatRadius(radiusM)} radius`;
	if (dist === null) return r;
	if (dist <= radiusM) return `${r} · you are here`;
	return `${r} · ${formatDistance(dist)} away`;
}

export function summaryTitle(count: number): string {
	return `${count} family ${count === 1 ? 'place' : 'places'}`;
}
export const SUMMARY_NOTE = `Server-side geofencing · ${RADIUS_MIN} m–${formatRadius(RADIUS_MAX)}`;

/** Members currently at a place (sharing members only — a paused member's position is hidden). */
export function membersHere(placeId: string, members: Member[]): Member[] {
	return members.filter((m) => m.current_place?.id === placeId && !m.sharing_paused);
}

const firstName = (n: string) => n.trim().split(/\s+/)[0] || n;

function joinNames(names: string[]): string {
	if (names.length <= 1) return names[0] ?? '';
	if (names.length === 2) return `${names[0]} & ${names[1]}`;
	return `${names.slice(0, -1).join(', ')} & ${names[names.length - 1]}`;
}

/**
 * "Bram & Clara are here since 08:12" / "You are here since 08:12" / "No one here right now".
 * Time is the earliest arrival among the people shown (their `stationary_since`).
 */
export function hereCopy(
	here: Member[],
	selfId: string | null,
	nowSec: number,
	timeZone?: string
): string {
	if (here.length === 0) return 'No one here right now';
	const names = here.map((m) => (m.user.id === selfId ? 'You' : firstName(m.user.display_name)));
	// "You" leads the list.
	names.sort((a, b) => (a === 'You' ? -1 : b === 'You' ? 1 : 0));
	const verb = names.length === 1 && names[0] !== 'You' ? 'is' : 'are';
	const since = here
		.map((m) => m.stationary_since ?? null)
		.filter((v): v is number => v !== null && v > 0);
	const tail = since.length ? ` since ${formatSince(Math.min(...since), nowSec, timeZone)}` : '';
	return `${joinNames(names)} ${verb} here${tail}`;
}

// ------------------------------------------------------------------------------ dwell stats

export type DwellMember = { user_id: string; display_name: string; dwell: number };
export type DwellBar = {
	userId: string;
	name: string;
	seconds: number;
	label: string;
	pct: number;
};

/** Bars for people who spent at least a minute here, longest first; pct is relative to the max. */
export function dwellBars(members: DwellMember[]): DwellBar[] {
	const kept = members.filter((m) => m.dwell >= 60).sort((a, b) => b.dwell - a.dwell);
	const max = kept[0]?.dwell ?? 0;
	return kept.map((m) => ({
		userId: m.user_id,
		name: firstName(m.display_name),
		seconds: m.dwell,
		label: formatDuration(m.dwell),
		pct: max ? Math.max(6, Math.round((m.dwell / max) * 100)) : 0
	}));
}

/** "Alice 6 h 12 m · Bram 4 h 05 m" or the empty copy. */
export function dwellSummary(bars: DwellBar[]): string {
	return bars.length ? bars.map((b) => `${b.name} ${b.label}`).join(' · ') : 'No visits yet today';
}
