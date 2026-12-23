// The lazily loaded map engine: MapLibre GL JS + its worker + the Hearth style. This module is only
// reached through dynamic import(). MapLibre's prebuilt ES module is shipped untouched as its own
// hashed asset (`maplibre-gl.<hash>.mjs`, excluded from the 400 KB app budget) and
// imported at runtime from the same origin, so the CSP stays script-src 'self'.
import type * as ML from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import mlUrl from 'maplibre-gl/dist/maplibre-gl.mjs?url';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url';
import './markers.css';
import type { MapMode } from './style';
import { styleFor } from './styles';
import { MemberMarkers, PlacePins } from './markers';
import { session } from '../api/client';
import { privateRequestTransform, type MapSource } from './source';

const ml = (await import(/* @vite-ignore */ mlUrl)) as typeof ML;
ml.setWorkerUrl(workerUrl);

export { ml, MemberMarkers, PlacePins };
export type { MapMode };

export type CreateMapOptions = {
	center: [number, number];
	zoom: number;
	interactive?: boolean;
};

export function createMap(
	container: HTMLElement,
	mode: MapMode,
	source: MapSource,
	o: CreateMapOptions
): ML.Map {
	const map = new ml.Map({
		container,
		style: styleFor(mode, source),
		// MapLibre fetches tiles itself: attach the session token to requests for the Hearth
		// private map (same origin only; nothing is ever added to third-party requests).
		transformRequest: privateRequestTransform(location.origin, () => session.accessToken),
		center: o.center,
		zoom: o.zoom,
		interactive: o.interactive ?? true,
		attributionControl: false,
		dragRotate: false,
		pitchWithRotate: false,
		touchPitch: false,
		maxPitch: 0,
		fadeDuration: 180,
		maxZoom: 19,
		minZoom: 2,
		canvasContextAttributes: { antialias: true }
	});
	map.touchZoomRotate.disableRotation();
	map.keyboard.disableRotation();
	return map;
}

/** Swap light/dark and/or the map source, keeping app-owned sources and layers (ids "hearth-"). */
export function setMapStyle(map: ML.Map, mode: MapMode, source: MapSource) {
	map.setStyle(styleFor(mode, source), {
		transformStyle: (prev, next) => {
			if (!prev) return next;
			const keepSources = Object.fromEntries(
				Object.entries(prev.sources).filter(([id]) => id.startsWith('hearth-'))
			);
			const keepLayers = prev.layers.filter((l) => l.id.startsWith('hearth-'));
			return {
				...next,
				sources: { ...next.sources, ...keepSources },
				layers: [...next.layers, ...keepLayers]
			};
		}
	});
}
