<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { GeoJSONSource, Map as MLMap } from 'maplibre-gl';
	import type { FeatureCollection } from 'geojson';
	import type { Member } from '../api/types';
	import { app } from '../app/app.svelte';
	import { theme } from '../app/theme.svelte';
	import { canInvite } from '../family/logic';
	import { formatAgeShort } from '../format/age';
	import { firstName, freshness, initials } from '../format/freshness';
	import MapCanvas from '../map/MapCanvas.svelte';
	import { mapSource } from '../map/source.svelte';
	import { DEFAULT_CENTER, DEFAULT_ZOOM, MEMBER_ZOOM } from '../map/config';
	import { circlePolygon, visiblePadding } from '../map/geo-math';
	import type { Engine } from '../map/load';
	import type { MarkerModel, MemberMarkers, PlacePins } from '../map/markers';
	import { mapColors } from '../map/style';
	import { editorQuery, exceedsSlop, LONG_PRESS_MS } from '../places/logic';
	import Banner from '../ui/Banner.svelte';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import BottomSheet from './BottomSheet.svelte';
	import FamilyPill from './FamilyPill.svelte';
	import MemberCard from './MemberCard.svelte';
	import { peekExtra, pingNotes } from '../ping/notes.svelte';
	import MemberPager from './MemberPager.svelte';
	import MemberStrip from './MemberStrip.svelte';

	let { visible = true }: { visible?: boolean } = $props();

	const COLLAPSED = 186;
	const EXPANDED = 366;
	/** Lowest sheet position: grabber + the member's name row, for the most map (owner request). */
	const MINIMIZED = 84;
	const MIN_KEY = 'hearth.sheetMinimized';

	let map: MLMap | null = null;
	let markers: MemberMarkers | null = null;
	let pins: PlacePins | null = null;
	let topEl: HTMLDivElement;
	let homeEl: HTMLDivElement;
	let expanded = $state(false);
	let minimized = $state(readMinimized());
	function readMinimized(): boolean {
		try {
			return localStorage.getItem(MIN_KEY) === '1';
		} catch {
			return false;
		}
	}
	$effect(() => {
		try {
			localStorage.setItem(MIN_KEY, minimized ? '1' : '0');
		} catch {
			/* private mode: keep it for this session only */
		}
	});
	// Compact (ⓘ) attribution like native map SDKs; tap expands the full credits.
	let attribOpen = $state(false);
	let sheetVisible = COLLAPSED;
	let cameraDone = false;

	const members = $derived(app.members);
	const selected = $derived(app.selected);
	const index = $derived(
		Math.max(
			0,
			members.findIndex((m) => m.user.id === selected?.user.id)
		)
	);
	const loading = $derived(!app.hasData);
	// Grow the peek by one line when the selected member shows a ping note under the buttons.
	const collapsedH = $derived(COLLAPSED + peekExtra(pingNotes[selected?.user.id ?? '']));

	function padding() {
		const top = topEl ? topEl.getBoundingClientRect().bottom + 12 : 160;
		return visiblePadding(top, sheetVisible + 16);
	}

	function flyToMember(id: string, instant = false) {
		const m = app.fam.members[id];
		const loc = m?.last_location;
		if (!map || !loc) return;
		const zoom = Math.max(map.getZoom(), MEMBER_ZOOM);
		const opts = { center: [loc.lon, loc.lat] as [number, number], zoom, padding: padding() };
		if (instant || theme.reducedMotion) map.jumpTo(opts);
		else map.flyTo({ ...opts, duration: 700, curve: 1.3, essential: false });
	}

	function fitFamily() {
		if (!map) return;
		const pts = members.map((m) => m.last_location).filter((l) => l != null);
		if (pts.length === 0) return;
		if (pts.length === 1) return flyToMember(members.find((m) => m.last_location)!.user.id);
		let [w, s, e, n] = [180, 90, -180, -90];
		for (const p of pts) {
			w = Math.min(w, p.lon);
			e = Math.max(e, p.lon);
			s = Math.min(s, p.lat);
			n = Math.max(n, p.lat);
		}
		const pad = padding();
		map.fitBounds(
			[
				[w, s],
				[e, n]
			],
			{
				padding: { top: pad.top + 40, bottom: pad.bottom + 40, left: 56, right: 56 },
				maxZoom: 16,
				duration: theme.reducedMotion ? 0 : 700
			}
		);
	}

	function select(id: string, fly = true) {
		app.select(id);
		if (fly) flyToMember(id);
	}

	function invite() {
		if (canInvite(app.role)) void goto(resolve('/settings/invite'));
		else toasts.show('Only the family owner can invite new members.');
	}

	// Long-press on empty ground → "Add place" editor with the pin at that point.
	let ring = $state<{ x: number; y: number } | null>(null);
	let pressTimer: ReturnType<typeof setTimeout> | null = null;

	function bindLongPress(m: MLMap) {
		const el = m.getCanvasContainer();
		let start: { x: number; y: number; ox: number; oy: number } | null = null;
		const cancel = () => {
			if (pressTimer) clearTimeout(pressTimer);
			pressTimer = null;
			start = null;
			ring = null;
		};
		el.addEventListener('pointerdown', (e) => {
			if (!e.isPrimary || (e.target as HTMLElement).closest('.maplibregl-marker')) return cancel();
			cancel();
			const box = el.getBoundingClientRect();
			const home = homeEl.getBoundingClientRect();
			start = { x: e.clientX, y: e.clientY, ox: e.clientX - box.left, oy: e.clientY - box.top };
			const at = start;
			ring = { x: e.clientX - home.left, y: e.clientY - home.top };
			pressTimer = setTimeout(() => {
				const ll = m.unproject([at.ox, at.oy]);
				cancel();
				navigator.vibrate?.(12);
				// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved below
				void goto(`${resolve('/places/edit')}${editorQuery({ lat: ll.lat, lon: ll.lng })}`);
			}, LONG_PRESS_MS);
		});
		el.addEventListener('pointermove', (e) => {
			if (start && exceedsSlop(e.clientX - start.x, e.clientY - start.y)) cancel();
		});
		for (const t of ['pointerup', 'pointercancel', 'wheel']) el.addEventListener(t, cancel);
		m.on('movestart', cancel);
		m.on('zoomstart', cancel);
	}

	function onready(m: MLMap, engine: Engine) {
		map = m;
		bindLongPress(m);
		markers = new engine.MemberMarkers(engine.ml, m, (id) => select(id));
		markers.reducedMotion = theme.reducedMotion;
		pins = new engine.PlacePins(engine.ml, m);
		m.on('style.load', () => placeLayers());
		if (m.isStyleLoaded()) placeLayers();
		m.on('click', () => (expanded = false));
		sync();
	}

	function placeLayers() {
		if (!map) return;
		const c = mapColors(theme.mode);
		const data = placeGeo();
		const src = map.getSource<GeoJSONSource>('hearth-places');
		if (!src) {
			map.addSource('hearth-places', { type: 'geojson', data });
			map.addLayer({
				id: 'hearth-place-disc',
				type: 'fill',
				source: 'hearth-places',
				paint: { 'fill-color': c['place-disc'], 'fill-opacity': 0.08 }
			});
			map.addLayer({
				id: 'hearth-place-ring',
				type: 'line',
				source: 'hearth-places',
				paint: {
					'line-color': c['place-disc'],
					'line-opacity': 0.45,
					'line-width': 1.5,
					'line-dasharray': [3, 2.5]
				}
			});
		} else {
			void src.setData(data);
			map.setPaintProperty('hearth-place-disc', 'fill-color', c['place-disc']);
			map.setPaintProperty('hearth-place-ring', 'line-color', c['place-disc']);
		}
	}

	function placeGeo(): FeatureCollection {
		return {
			type: 'FeatureCollection',
			features: app.fam.places.map((p) => ({
				type: 'Feature',
				properties: { id: p.id },
				geometry: { type: 'Polygon', coordinates: [circlePolygon(p.lon, p.lat, p.radius_m)] }
			}))
		};
	}

	function models(): MarkerModel[] {
		const out: MarkerModel[] = [];
		for (const m of members) {
			const loc = m.last_location;
			if (!loc) continue;
			const f = freshness(m, app.now);
			out.push({
				id: m.user.id,
				name: m.user.display_name,
				initials: initials(m.user.display_name),
				color: m.user.avatar_color,
				photoUrl: app.avatarUrl(m),
				lat: loc.lat,
				lon: loc.lon,
				accuracyM: loc.accuracy_m ?? null,
				headingDeg: f.state === 'moving' ? (loc.heading_deg ?? null) : null,
				state: f.state,
				placeIcon: f.state === 'stationary' ? f.icon : null,
				label: f.label,
				callout: `${m.user.id === app.selfId ? 'You' : firstName(m.user.display_name)} · ${
					f.state === 'paused' ? 'paused' : formatAgeShort(f.ageSec ?? 0)
				}`
			});
		}
		return out;
	}

	function sync() {
		if (!map || !markers) return;
		markers.reducedMotion = theme.reducedMotion;
		markers.update(models(), selected?.user.id ?? null);
		pins?.update(
			app.fam.places.map((p) => ({
				id: p.id,
				name: p.name,
				icon: p.icon,
				lat: p.lat,
				lon: p.lon,
				occupied: members.some((m) => m.current_place?.id === p.id && !m.sharing_paused)
			}))
		);
		if (map.getSource('hearth-places')) placeLayers();
		if (!cameraDone && app.hasData) {
			cameraDone = true;
			if (selected?.last_location) flyToMember(selected.user.id, true);
			else fitFamily();
		}
	}

	$effect(() => {
		// Re-run on any family / clock / selection / theme change.
		void app.fam;
		void app.now;
		void app.avatars;
		void selected;
		void theme.mode;
		sync();
	});

	$effect(() => {
		if (visible && map) requestAnimationFrame(() => map?.resize());
	});

	// Keep the selected member in the visible window when the top chrome grows or shrinks
	// (e.g. the "can't reach server" banner appears) — a banner must never cover the marker.
	$effect(() => {
		if (!topEl) return;
		let lastH = topEl.getBoundingClientRect().height;
		const ro = new ResizeObserver(() => {
			const h = topEl.getBoundingClientRect().height;
			if (Math.abs(h - lastH) < 4) return;
			lastH = h;
			if (map && cameraDone && selected?.last_location) flyToMember(selected.user.id);
		});
		ro.observe(topEl);
		return () => ro.disconnect();
	});

	function onSheet(px: number) {
		sheetVisible = px;
		homeEl?.style.setProperty('--sheet-visible', `${px}px`);
	}
</script>

<div class="home" bind:this={homeEl} style:--sheet-visible="{minimized ? MINIMIZED : collapsedH}px">
	<MapCanvas center={DEFAULT_CENTER} zoom={DEFAULT_ZOOM} {onready} />

	{#if ring}
		<span class="lpring" style:left="{ring.x}px" style:top="{ring.y}px" aria-hidden="true"></span>
	{/if}

	<div class="top" bind:this={topEl}>
		<FamilyPill
			name={app.family?.name ?? null}
			count={members.length}
			conn={app.conn}
			oninvite={invite}
		/>
		<MemberStrip
			{members}
			selectedId={selected?.user.id ?? null}
			{loading}
			onselect={(id: string) => select(id)}
			oninvite={invite}
		/>
		{#if app.conn === 'unreachable'}
			<Banner
				variant="err"
				icon="cloud-off"
				title="Can’t reach server — showing last known locations"
				action={{ label: 'Retry', run: () => app.retry() }}
			>
				Check your connection (or your VPN / home Wi-Fi).
			</Banner>
		{/if}
	</div>

	<div class="controls">
		<button type="button" class="ctrl glass" aria-label="Show whole family" onclick={fitFamily}>
			<Icon name="family" size={20} />
		</button>
		<button
			type="button"
			class="ctrl glass"
			aria-label="Centre on selected member"
			onclick={() => selected && flyToMember(selected.user.id)}
		>
			<Icon name="locate" size={20} />
		</button>
	</div>

	<div class="attrib" class:open={attribOpen}>
		<button
			class="attrib-btn"
			aria-label="Map attribution"
			aria-expanded={attribOpen}
			onclick={() => (attribOpen = !attribOpen)}
		>
			<Icon name="info" size={14} />
		</button>
		{#if mapSource.effective === 'online'}
			<a href="https://openfreemap.org" target="_blank" rel="noopener">OpenFreeMap</a>
			<a href="https://www.openmaptiles.org/" target="_blank" rel="noopener">© OpenMapTiles</a>
		{/if}
		<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">
			© OpenStreetMap contributors
		</a>
		{#if mapSource.effective === 'private'}
			<a href="https://protomaps.com" target="_blank" rel="noopener">Protomaps</a>
		{/if}
	</div>

	<BottomSheet
		{collapsedH}
		expandedH={EXPANDED}
		minH={MINIMIZED}
		bind:expanded
		bind:minimized
		onvisible={onSheet}
	>
		{#snippet header()}
			{#if members.length > 1}
				<span class="dots" aria-hidden="true">
					{#each members as m, i (m.user.id)}
						<span class="d" class:on={i === index}></span>
					{/each}
				</span>
			{/if}
		{/snippet}
		{#if loading}
			<div class="sk" aria-label="Loading family">
				<div class="row">
					<span class="skeleton" style="width:48px;height:48px;border-radius:50%"></span>
					<div class="col">
						<span class="skeleton" style="width:60%;height:18px"></span>
						<span class="skeleton" style="width:45%;height:22px;border-radius:999px"></span>
					</div>
				</div>
				<span class="skeleton" style="width:70%;height:12px"></span>
				<div class="row">
					<span class="skeleton" style="flex:1;height:48px;border-radius:999px"></span>
					<span class="skeleton" style="flex:1;height:48px;border-radius:999px"></span>
				</div>
			</div>
		{:else}
			<MemberPager {members} {index} onchange={(i: number) => select(members[i].user.id)}>
				{#snippet card(m: Member, active: boolean)}
					<MemberCard member={m} {active} {expanded} onping={() => markers?.pingWave(m.user.id)} />
				{/snippet}
			</MemberPager>
		{/if}
	</BottomSheet>
</div>

<style>
	.home {
		position: absolute;
		inset: 0;
		overflow: hidden;
	}
	.home :global(.maplibregl-canvas-container) {
		-webkit-touch-callout: none;
		-webkit-user-select: none;
		user-select: none;
	}
	.lpring {
		position: absolute;
		z-index: 8;
		width: 64px;
		height: 64px;
		margin: -32px 0 0 -32px;
		border-radius: 50%;
		border: 2.5px solid var(--accent);
		background: color-mix(in srgb, var(--accent) 14%, transparent);
		pointer-events: none;
		animation: lp 550ms cubic-bezier(0.22, 1, 0.36, 1) both;
	}
	@keyframes lp {
		from {
			opacity: 0;
			transform: scale(0.3);
		}
		30% {
			opacity: 1;
		}
		to {
			transform: scale(1);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.lpring {
			animation: none;
		}
	}
	.top {
		position: absolute;
		z-index: 10;
		top: 0;
		left: 0;
		right: 0;
		padding: calc(env(safe-area-inset-top) + 8px) max(12px, env(safe-area-inset-right)) 0
			max(12px, env(safe-area-inset-left));
		display: flex;
		flex-direction: column;
		gap: 8px;
		pointer-events: none;
	}
	.top > :global(*) {
		pointer-events: auto;
	}
	.controls {
		position: absolute;
		z-index: 10;
		right: max(12px, env(safe-area-inset-right));
		bottom: calc(var(--sheet-visible) + 12px);
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.ctrl {
		width: 48px;
		height: 48px;
		border-radius: 16px;
		display: grid;
		place-items: center;
		color: var(--text-primary);
		transition: transform 120ms var(--ease-out);
	}
	.ctrl:active {
		transform: scale(0.92);
	}
	.attrib {
		position: absolute;
		z-index: 9;
		left: max(12px, env(safe-area-inset-left));
		bottom: calc(var(--sheet-visible) + 14px);
		display: flex;
		align-items: center;
		max-width: 26px;
		height: 26px;
		overflow: hidden;
		border-radius: 13px;
		background: var(--bg-glass);
		-webkit-backdrop-filter: blur(16px) saturate(1.6);
		backdrop-filter: blur(16px) saturate(1.6);
		border: 1px solid var(--border-subtle);
		font-size: 10.5px;
		white-space: nowrap;
		transition: max-width var(--dur-base) var(--ease-out);
	}
	.attrib.open {
		max-width: calc(100% - 96px);
		padding-right: 10px;
	}
	.attrib-btn {
		flex: none;
		display: grid;
		place-items: center;
		width: 24px;
		height: 24px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--text-muted);
	}
	.attrib a {
		color: var(--text-muted);
		margin-right: 6px;
	}
	.attrib:not(.open) a {
		visibility: hidden;
	}
	.dots {
		display: flex;
		gap: 5px;
		align-items: center;
		height: 6px;
	}
	.d {
		width: 6px;
		height: 6px;
		border-radius: 3px;
		background: var(--border-strong);
		transition:
			width var(--dur-base) var(--ease-out),
			background-color var(--dur-base);
	}
	.d.on {
		width: 16px;
		background: var(--accent);
	}
	.sk {
		padding: 0 16px;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.sk .row {
		display: flex;
		gap: 12px;
		align-items: center;
	}
	.sk .col {
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
</style>
