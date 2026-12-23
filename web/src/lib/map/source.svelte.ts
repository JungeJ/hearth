// Per-device map source choice + what the server offers (GET /config → private_map).
import { api } from '../api/client';
import {
	effectiveSource,
	MAP_SOURCE_KEY,
	NO_PRIVATE_MAP,
	parseMapSource,
	parsePrivateMap,
	type MapSource,
	type PrivateMapInfo
} from './source';

class MapSourceState {
	pref = $state<MapSource>(read());
	info = $state<PrivateMapInfo>(NO_PRIVATE_MAP);
	private loading: Promise<void> | null = null;

	/** What maps actually draw: the choice, falling back to online when the server has no map. */
	get effective(): MapSource {
		return effectiveSource(this.pref, this.info.available);
	}

	set(p: MapSource) {
		this.pref = p;
		try {
			if (p === 'online') localStorage.removeItem(MAP_SOURCE_KEY);
			else localStorage.setItem(MAP_SOURCE_KEY, p);
		} catch {
			/* storage blocked: the choice lasts until reload */
		}
	}

	/** Fetch /config once (or again with force). Never rejects; failure means "no private map". */
	load(force = false): Promise<void> {
		if (force || !this.loading) {
			this.loading = (async () => {
				try {
					const { data } = await api.GET('/config');
					this.info = parsePrivateMap(data);
				} catch {
					this.info = NO_PRIVATE_MAP;
				}
			})();
		}
		return this.loading;
	}

	/** Resolves once /config is known, so a map never starts on the wrong source. */
	whenReady(): Promise<void> {
		return this.pref === 'online' ? Promise.resolve() : this.load();
	}
}

function read(): MapSource {
	try {
		return parseMapSource(
			typeof localStorage === 'undefined' ? null : localStorage.getItem(MAP_SOURCE_KEY)
		);
	} catch {
		return 'online';
	}
}

export const mapSource = new MapSourceState();
