// Network calls for places and their stats (thin wrappers over the typed client; decisions live in
// logic.ts). Every function resolves; failures are values, never throws.
import { api } from '../api/client';
import type { Place, PlaceWifi, WifiSuggestion } from '../api/types';
import { apiIcon, placeErrorMessage, wifiErrorMessage } from './logic';

export type SaveInput = {
	name: string;
	lat: number;
	lon: number;
	radius: number;
	icon: string;
	audience: 'all' | 'some';
	memberIds: string[];
};
export type Saved = { place: Place; error?: undefined } | { place?: undefined; error: string };

const serverMessage = (error: unknown): string | null =>
	(error as { error?: { message?: string } } | undefined)?.error?.message ?? null;

/** POST /families/{id}/places, or PUT /places/{id} when `id` is given. */
export async function savePlace(familyId: string, input: SaveInput, id?: string): Promise<Saved> {
	const body = {
		name: input.name.trim(),
		lat: input.lat,
		lon: input.lon,
		radius_m: Math.round(input.radius),
		icon: apiIcon(input.icon),
		audience: input.audience,
		member_ids: input.audience === 'some' ? input.memberIds : []
	};
	try {
		const res = id
			? await api.PUT('/places/{id}', { params: { path: { id } }, body })
			: await api.POST('/families/{id}/places', { params: { path: { id: familyId } }, body });
		if (res.data) return { place: res.data };
		return { error: placeErrorMessage(res.response.status, serverMessage(res.error)) };
	} catch {
		return { error: placeErrorMessage(0) };
	}
}

export async function deletePlace(
	id: string
): Promise<{ ok: true } | { ok: false; error: string }> {
	try {
		const { response, error } = await api.DELETE('/places/{id}', { params: { path: { id } } });
		if (response.ok) return { ok: true };
		return { ok: false, error: placeErrorMessage(response.status, serverMessage(error)) };
	} catch {
		return { ok: false, error: placeErrorMessage(0) };
	}
}

/** GET /families/{id}/places → fresh list, or null (offline). */
export async function fetchPlaces(familyId: string): Promise<Place[] | null> {
	try {
		const { data } = await api.GET('/families/{id}/places', { params: { path: { id: familyId } } });
		return data?.places ?? null;
	} catch {
		return null;
	}
}

// ---- Wi-Fi anchors ----

export type WifiState = { wifi: PlaceWifi[]; suggestions: WifiSuggestion[] };
export type WifiResult<T> = { ok: true; value: T } | { ok: false; error: string };

/** Anchors + suggestions for a place, or null (offline / not allowed). */
export async function fetchWifi(id: string): Promise<WifiState | null> {
	try {
		const params = { params: { path: { id } } };
		const [a, s] = await Promise.all([
			api.GET('/places/{id}/wifi', params),
			api.GET('/places/{id}/wifi/suggestions', params)
		]);
		if (!a.data || !s.data) return null;
		return { wifi: a.data.wifi, suggestions: s.data.suggestions };
	} catch {
		return null;
	}
}

export async function addWifi(id: string, suggestionId: string): Promise<WifiResult<PlaceWifi>> {
	try {
		const { data, response } = await api.POST('/places/{id}/wifi', {
			params: { path: { id } },
			body: { suggestion_id: suggestionId }
		});
		return data
			? { ok: true, value: data }
			: { ok: false, error: wifiErrorMessage(response.status) };
	} catch {
		return { ok: false, error: wifiErrorMessage(0) };
	}
}

export async function removeWifi(id: string, wifiId: string): Promise<WifiResult<null>> {
	try {
		const { response } = await api.DELETE('/places/{id}/wifi/{wifiId}', {
			params: { path: { id, wifiId } }
		});
		return response.ok
			? { ok: true, value: null }
			: { ok: false, error: wifiErrorMessage(response.status) };
	} catch {
		return { ok: false, error: wifiErrorMessage(0) };
	}
}

/** GET /places/{id}/stats?date → today's dwell per member, or null. */
export async function fetchStats(id: string, date: string) {
	try {
		const { data } = await api.GET('/places/{id}/stats', {
			params: { path: { id }, query: { date } }
		});
		return data?.members ?? null;
	} catch {
		return null;
	}
}
