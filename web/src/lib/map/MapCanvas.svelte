<script lang="ts">
	import { onMount } from 'svelte';
	import type { Map as MLMap } from 'maplibre-gl';
	import { loadEngine, type Engine } from './load';
	import { resolve } from '$app/paths';
	import { theme } from '../app/theme.svelte';
	import { session } from '../api/client';
	import { inBounds, type MapSource } from './source';
	import { mapSource } from './source.svelte';

	let {
		center,
		zoom,
		interactive = true,
		label = 'Family map',
		onready
	}: {
		center: [number, number];
		zoom: number;
		interactive?: boolean;
		label?: string;
		onready: (map: MLMap, engine: Engine) => void;
	} = $props();

	let el: HTMLDivElement;
	let map: MLMap | null = null;
	let engine: Engine | null = null;
	let loaded = $state(false);
	let failed = $state(false);
	let appliedMode: string | null = null;
	let appliedSource: MapSource | null = null;
	// Centre outside the private map's area: tiles are missing there, so say so.
	let outside = $state(false);
	let lastRefresh = 0;

	function checkBounds() {
		if (!map || mapSource.effective !== 'private') {
			outside = false;
			return;
		}
		const c = map.getCenter();
		outside = !inBounds(c.lng, c.lat, mapSource.info.bounds);
	}

	onMount(() => {
		let cancelled = false;
		// Wait for /config when the private map is chosen, so no request ever goes to the wrong host.
		Promise.all([loadEngine(), mapSource.whenReady()])
			.then(([e]) => {
				if (cancelled) return;
				engine = e;
				appliedMode = theme.mode;
				appliedSource = mapSource.effective;
				map = e.createMap(el, theme.mode, appliedSource, { center, zoom, interactive });
				map.on('moveend', checkBounds);
				// Access tokens are short-lived: a 401 on a private tile refreshes the session
				// (authFetch retries once) and restyles so the failed tiles are requested again.
				map.on('error', (ev) => {
					const status = (ev.error as { status?: number } | undefined)?.status;
					if (status !== 401 || appliedSource !== 'private' || Date.now() - lastRefresh < 20_000)
						return;
					lastRefresh = Date.now();
					void session
						.authFetch(new Request('/api/v1/me'))
						.then((r) => {
							if (r.ok && map && engine) engine.setMapStyle(map, theme.mode, mapSource.effective);
						})
						.catch(() => {});
				});
				checkBounds();
				map.once('load', () => (loaded = true));
				// Even without tiles (offline / blocked) the canvas + markers are usable.
				setTimeout(() => (loaded = true), 1200);
				onready(map, e);
			})
			.catch(() => (failed = true));
		const ro = new ResizeObserver(() => map?.resize());
		ro.observe(el);
		return () => {
			cancelled = true;
			ro.disconnect();
			map?.remove();
			map = null;
		};
	});

	$effect(() => {
		const m = theme.mode;
		const src = mapSource.effective;
		void mapSource.info; // re-check the bounds note when the server's map changes
		if (map && engine && (appliedMode !== m || appliedSource !== src)) {
			appliedMode = m;
			appliedSource = src;
			engine.setMapStyle(map, m, src);
		}
		checkBounds();
	});
</script>

<div class="map" class:loaded class:failed bind:this={el} role="region" aria-label={label}></div>
{#if outside}
	<p class="nopm t-label" data-testid="no-private-map">
		No private map here — switch to the online map in
		<a href={resolve('/settings')}>Settings → Map</a>
	</p>
{/if}

<style>
	.map {
		position: absolute;
		inset: 0;
		background-color: var(--map-land);
		overflow: hidden;
	}
	.map :global(.maplibregl-canvas-container),
	.map :global(canvas) {
		outline: none;
	}
	.map :global(.maplibregl-canvas) {
		opacity: 0;
		transition: opacity 400ms var(--ease-out);
	}
	.map.loaded :global(.maplibregl-canvas) {
		opacity: 1;
	}
	.nopm {
		position: absolute;
		z-index: 8;
		left: 50%;
		transform: translateX(-50%);
		bottom: calc(var(--sheet-visible, 0px) + 48px);
		max-width: min(92%, 360px);
		margin: 0;
		padding: 6px 12px;
		border-radius: var(--radius-pill);
		background: var(--bg-glass);
		-webkit-backdrop-filter: blur(16px) saturate(1.6);
		backdrop-filter: blur(16px) saturate(1.6);
		color: var(--text-secondary);
		text-align: center;
	}
	.nopm a {
		color: var(--text-primary);
		text-decoration: underline;
	}
</style>
