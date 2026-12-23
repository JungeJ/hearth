<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import type { GeoJSONSource, Map as MLMap } from 'maplibre-gl';
	import { untrack } from 'svelte';
	import { app } from '../app/app.svelte';
	import { theme } from '../app/theme.svelte';
	import { DEFAULT_CENTER } from '../map/config';
	import MapCanvas from '../map/MapCanvas.svelte';
	import { mapColors } from '../map/style';
	import Avatar from '../ui/Avatar.svelte';
	import Banner from '../ui/Banner.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Screen from '../ui/Screen.svelte';
	import TextField from '../ui/TextField.svelte';
	import { toasts } from '../ui/toast.svelte';
	import {
		audienceProblem,
		discOutOfView,
		formatCoords,
		formatRadius,
		parseCoords,
		parseEditorParams,
		placeIcon,
		PLACE_ICONS,
		radiusDisc,
		RADIUS_DEFAULT,
		RADIUS_MAX,
		RADIUS_MIN,
		RADIUS_STEP,
		snapRadius,
		toggleMember,
		validatePlaceFields,
		zoomForRadius,
		type Audience,
		type PlaceErrors
	} from './logic';
	import { fetchPlaces, savePlace } from './places';
	import WifiAnchors from './WifiAnchors.svelte';

	const params = untrack(() => parseEditorParams(page.url.search));
	const editingId = params.id;
	const existing = $derived(
		editingId ? (app.fam.places.find((p) => p.id === editingId) ?? null) : null
	);
	// Deep link (`/places/edit?id=`) before the list is loaded: fetch the family's places on demand.
	// `checked` flips once that fetch answered, so "not found" is only shown after a real lookup.
	let checked = $state(false);
	let loadFailed = $state(false);
	const missing = $derived(!!editingId && !existing && checked && !loadFailed);
	$effect(() => {
		const fid = app.family?.id;
		if (!editingId || existing || !fid || checked) return;
		let live = true;
		void fetchPlaces(fid).then((list) => {
			if (!live) return;
			if (list) app.setPlaces(list);
			else loadFailed = true;
			checked = true;
		});
		return () => (live = false);
	});

	// Where a new place starts: the long-press point, else the viewer, else the family, else a default.
	function startPoint(): [number, number] {
		if (params.lat !== null && params.lon !== null) return [params.lon, params.lat];
		const mine = app.self?.last_location;
		if (mine) return [mine.lon, mine.lat];
		const any = app.members.find((m) => m.last_location)?.last_location;
		return any ? [any.lon, any.lat] : DEFAULT_CENTER;
	}

	let name = $state('');
	let icon = $state<string>('home');
	let radius = $state(RADIUS_DEFAULT);
	let audience = $state<Audience>('all');
	let memberIds = $state<string[]>([]);
	let lon = $state(0);
	let lat = $state(0);
	let start = $state<[number, number] | null>(null);
	let touched = $state(false);
	let errors = $state<PlaceErrors>({});
	let serverError = $state<string | null>(null);
	let saving = $state(false);
	let lifting = $state(false);
	let editingCoords = $state(false);
	let coordText = $state('');

	// Initialise once: immediately for a new place, when the place is known for an edit. `existing`
	// is read outside `untrack` so the effect re-runs when a deep link's places arrive.
	$effect(() => {
		if (start) return;
		const known = existing;
		untrack(() => {
			if (editingId) {
				if (!known) return;
				name = known.name;
				icon = known.icon;
				radius = snapRadius(known.radius_m);
				audience = known.audience === 'some' ? 'some' : 'all';
				memberIds = [...known.member_ids];
				start = [known.lon, known.lat];
			} else {
				start = startPoint();
			}
			if (start) [lon, lat] = start;
		});
	});

	const nameErrors = $derived(touched ? validatePlaceFields({ name, lat, lon, radius }) : {});
	const nameError = $derived(nameErrors.name ?? null);
	const audienceError = $derived(audienceProblem(audience, memberIds));
	const pct = $derived(((radius - RADIUS_MIN) / (RADIUS_MAX - RADIUS_MIN)) * 100);

	// ---------------------------------------------------------------- map
	let map: MLMap | null = null;
	let mapEl: HTMLDivElement | undefined = $state();
	let appliedMode: string | null = null;
	let raf = 0;

	const viewMin = () => Math.min(mapEl?.clientWidth || 340, mapEl?.clientHeight || 280);

	function onready(m: MLMap) {
		map = m;
		// `isStyleLoaded()` is false while tiles stream in, so retry on every style event instead.
		m.on('style.load', syncDisc);
		m.on('styledata', syncDisc);
		m.on('load', syncDisc);
		syncDisc();
		m.on('movestart', (e) => (lifting = !!(e as { originalEvent?: unknown }).originalEvent));
		m.on('move', () => {
			cancelAnimationFrame(raf);
			raf = requestAnimationFrame(() => {
				const c = m.getCenter();
				lat = c.lat;
				lon = c.lng;
			});
		});
		m.on('moveend', () => {
			lifting = false;
			const c = m.getCenter();
			lat = c.lat;
			lon = c.lng;
		});
	}

	function syncDisc() {
		if (!map) return;
		const data = radiusDisc(lat, lon, radius) as unknown as GeoJSON.FeatureCollection;
		const c = mapColors(theme.mode);
		const src = map.getSource<GeoJSONSource>('hearth-edit');
		if (!src) {
			try {
				map.addSource('hearth-edit', { type: 'geojson', data });
				map.addLayer({
					id: 'hearth-edit-disc',
					type: 'fill',
					source: 'hearth-edit',
					paint: { 'fill-color': c['place-disc'], 'fill-opacity': 0.2 }
				});
				map.addLayer({
					id: 'hearth-edit-ring',
					type: 'line',
					source: 'hearth-edit',
					paint: {
						'line-color': c['place-disc'],
						'line-opacity': 0.85,
						'line-width': 2,
						'line-dasharray': [3, 2.5]
					}
				});
				appliedMode = theme.mode;
			} catch {
				// Style not ready yet — a later style event retries.
			}
		} else {
			void src.setData(data);
			if (appliedMode !== theme.mode && map.getLayer('hearth-edit-disc')) {
				appliedMode = theme.mode;
				map.setPaintProperty('hearth-edit-disc', 'fill-color', c['place-disc']);
				map.setPaintProperty('hearth-edit-ring', 'line-color', c['place-disc']);
			}
		}
	}

	$effect(() => {
		void lat;
		void lon;
		void radius;
		void theme.mode;
		syncDisc();
	});

	/** After releasing the slider: re-frame if the disc became a speck or overflows the view. */
	function reframe() {
		if (!map) return;
		if (!discOutOfView(radius, lat, map.getZoom(), viewMin())) return;
		const zoom = zoomForRadius(radius, lat, viewMin());
		if (theme.reducedMotion) map.jumpTo({ zoom });
		else map.easeTo({ zoom, duration: 450 });
	}

	function moveTo(p: { lat: number; lon: number }) {
		if (!map) return;
		const opts = { center: [p.lon, p.lat] as [number, number] };
		if (theme.reducedMotion) map.jumpTo(opts);
		else map.easeTo({ ...opts, duration: 500 });
	}

	function applyCoords() {
		editingCoords = false;
		const p = parseCoords(coordText);
		if (!p) {
			toasts.show('Couldn’t read those coordinates — try “52.3702, 4.8952”.');
			return;
		}
		moveTo(p);
	}

	function openCoords() {
		coordText = `${lat.toFixed(5)}, ${lon.toFixed(5)}`;
		editingCoords = true;
	}

	function focusInit(node: HTMLInputElement) {
		node.focus();
		node.select();
	}

	// ---------------------------------------------------------------- save
	async function save(e: SubmitEvent) {
		e.preventDefault();
		touched = true;
		serverError = null;
		errors = validatePlaceFields({ name, lat, lon, radius });
		if (Object.keys(errors).length || audienceError || !app.family || saving) return;
		saving = true;
		const res = await savePlace(
			app.family.id,
			{ name, lat, lon, radius, icon, audience, memberIds },
			editingId ?? undefined
		);
		saving = false;
		if (res.error !== undefined) {
			serverError = res.error;
			return;
		}
		const list = app.fam.places;
		app.setPlaces(
			editingId ? list.map((p) => (p.id === res.place.id ? res.place : p)) : [...list, res.place]
		);
		toasts.show(editingId ? `${res.place.name} updated` : `${res.place.name} added`);
		void goto(resolve('/places'));
	}

	function cancel() {
		void goto(resolve('/places'));
	}
</script>

<svelte:head><title>{editingId ? 'Edit place' : 'Add place'} · Hearth</title></svelte:head>

<Screen title={editingId ? 'Edit place' : 'Add place'}>
	<a class="back" href={resolve('/places')}><Icon name="back" size={18} /> Places</a>

	{#if missing}
		<Banner variant="warn" icon="info" title="That place no longer exists">
			It may have been deleted by someone else.
		</Banner>
		<Button variant="tonal" href={resolve('/places')}>Back to places</Button>
	{:else if editingId && !existing && loadFailed}
		<Banner variant="warn" icon="info" title="Couldn’t load this place">
			Check your connection and try again.
		</Banner>
		<Button variant="tonal" href={resolve('/places')}>Back to places</Button>
	{:else if !start}
		<div class="loading" role="status" aria-label="Loading place">
			<span class="skeleton" style="height:280px;border-radius:16px"></span>
		</div>
	{:else}
		<form class="editor" onsubmit={save} data-testid="place-editor" novalidate>
			<div class="mapbox" bind:this={mapEl}>
				<MapCanvas
					center={start}
					zoom={zoomForRadius(radius, start[1], 280)}
					label="Place location map"
					{onready}
				/>
				<div class="pin" class:lift={lifting} aria-hidden="true">
					<span class="drop"></span>
					<span class="glyph"><Icon name={placeIcon(icon)} size={15} stroke={2.4} /></span>
				</div>
				<span class="shadow" class:lift={lifting} aria-hidden="true"></span>

				{#if app.self?.last_location}
					<button
						type="button"
						class="locate glass"
						aria-label="Move the pin to my location"
						onclick={() => app.self?.last_location && moveTo(app.self.last_location)}
					>
						<Icon name="locate" size={20} />
					</button>
				{/if}

				{#if editingCoords}
					<input
						class="coord edit mono"
						aria-label="Coordinates (latitude, longitude)"
						bind:value={coordText}
						use:focusInit
						onblur={applyCoords}
						onkeydown={(e) => {
							if (e.key === 'Enter') {
								e.preventDefault();
								applyCoords();
							} else if (e.key === 'Escape') editingCoords = false;
						}}
					/>
				{:else}
					<button
						type="button"
						class="coord glass tabular mono"
						data-testid="place-coords"
						aria-label="Coordinates {formatCoords(lat, lon)}. Tap to type your own."
						onclick={openCoords}
					>
						{formatCoords(lat, lon)}
					</button>
				{/if}
				<div class="hint t-label glass" aria-hidden="true">Drag the map to place the pin</div>
			</div>

			<TextField
				label="Place name"
				bind:value={name}
				error={nameError}
				placeholder="Home, St. Ignatius School, Office"
				autocomplete="off"
				enterkeyhint="done"
				data-testid="place-name"
				oninput={() => (touched = true)}
			/>

			<div class="group">
				<span class="lab" id="icon-lab">Icon</span>
				<div class="icons" role="radiogroup" aria-labelledby="icon-lab">
					{#each PLACE_ICONS as ic (ic.id)}
						<div class="cell">
							<button
								type="button"
								role="radio"
								class="tile"
								class:on={icon === ic.id}
								aria-checked={icon === ic.id}
								aria-label={ic.label}
								data-testid="place-icon-{ic.id}"
								onclick={() => (icon = ic.id)}
							>
								<Icon name={ic.id} size={22} stroke={icon === ic.id ? 2.2 : 1.9} />
							</button>
							<span class="t-micro cap">{ic.label}</span>
						</div>
					{/each}
				</div>
			</div>

			<div class="group">
				<div class="rhead">
					<label class="lab" for="radius">Radius</label>
					<output class="badge tabular" for="radius" data-testid="place-radius-badge">
						{formatRadius(radius)}
					</output>
				</div>
				<input
					id="radius"
					class="range"
					type="range"
					min={RADIUS_MIN}
					max={RADIUS_MAX}
					step={RADIUS_STEP}
					bind:value={radius}
					style:--pct="{pct}%"
					data-testid="place-radius-slider"
					aria-valuetext={formatRadius(radius)}
					onchange={reframe}
				/>
				<div class="ends tabular t-micro" aria-hidden="true">
					<span>{formatRadius(RADIUS_MIN)}</span><span>{formatRadius(RADIUS_MAX)}</span>
				</div>
				<p class="note t-label">
					100–150 m is ideal for homes and schools; use 300 m+ for large campuses.
				</p>
				{#if errors.radius}<p class="err" role="alert">{errors.radius}</p>{/if}
				{#if errors.coords}<p class="err" role="alert">{errors.coords}</p>{/if}
			</div>

			<fieldset class="group who" data-testid="place-audience">
				<legend class="lab">Who is this place for?</legend>
				<div class="opts">
					<label class="opt" class:on={audience === 'all'}>
						<input
							type="radio"
							name="audience"
							value="all"
							checked={audience === 'all'}
							onchange={() => (audience = 'all')}
							data-testid="audience-all"
						/>
						<span>Everyone</span>
					</label>
					<label class="opt" class:on={audience === 'some'}>
						<input
							type="radio"
							name="audience"
							value="some"
							checked={audience === 'some'}
							onchange={() => (audience = 'some')}
							data-testid="audience-some"
						/>
						<span>Only some people</span>
					</label>
				</div>
				{#if audience === 'some'}
					<ul class="people" aria-label="People this place is for">
						{#each app.members as m (m.user.id)}
							<li>
								<label class="person" class:on={memberIds.includes(m.user.id)}>
									<input
										type="checkbox"
										checked={memberIds.includes(m.user.id)}
										onchange={() => (memberIds = toggleMember(memberIds, m.user.id))}
										data-testid="audience-member-{m.user.id}"
									/>
									<Avatar
										name={m.user.display_name}
										color={m.user.avatar_color}
										size={28}
										photo={app.avatarUrl(m)}
										showDot={false}
									/>
									<span class="pname">
										{m.user.id === app.selfId ? 'You' : m.user.display_name}
									</span>
								</label>
							</li>
						{/each}
					</ul>
					{#if audienceError}
						<p class="warn t-label" role="alert" data-testid="audience-warning">{audienceError}</p>
					{/if}
				{/if}
				<p class="note t-label">
					Arrivals and departures are only announced for the people chosen. Others are not checked
					against this place.
				</p>
			</fieldset>

			{#if existing}
				<WifiAnchors place={existing} />
			{/if}
			{#if serverError}
				<Banner variant="err" icon="alert" title="Couldn’t save this place">{serverError}</Banner>
			{/if}

			<div class="actions">
				<Button variant="tonal" onclick={cancel} data-testid="place-cancel">Cancel</Button>
				<Button
					type="submit"
					busy={saving}
					busyLabel="Saving"
					disabled={!!audienceError}
					data-testid="place-save"
				>
					Save place
				</Button>
			</div>
		</form>
	{/if}
</Screen>

<style>
	.back {
		display: inline-flex;
		align-items: center;
		gap: 2px;
		align-self: flex-start;
		min-height: 36px;
		margin: -8px 0 -4px;
		padding: 0 8px 0 0;
		font-weight: 600;
		color: var(--accent-ink);
	}
	.editor {
		display: flex;
		flex-direction: column;
		gap: 18px;
	}
	.mapbox {
		position: relative;
		height: clamp(240px, 36vh, 320px);
		border-radius: var(--radius-card);
		overflow: hidden;
		border: 1px solid var(--border-subtle);
		background: var(--map-land);
		touch-action: none;
	}
	.pin {
		position: absolute;
		left: 50%;
		top: 50%;
		width: 34px;
		height: 44px;
		margin: -38px 0 0 -17px;
		pointer-events: none;
		transition: transform 220ms var(--ease-out-back);
	}
	.pin.lift {
		transform: translateY(-9px);
	}
	.drop {
		position: absolute;
		left: 2px;
		width: 30px;
		height: 30px;
		border-radius: 50% 50% 50% 4px;
		transform: rotate(-45deg);
		background: var(--accent);
		border: 2px solid var(--bg-surface);
		box-shadow: var(--shadow-marker);
		transform-origin: center;
		top: 6px;
	}
	.glyph {
		position: absolute;
		left: 8px;
		top: 12px;
		width: 18px;
		height: 18px;
		display: grid;
		place-items: center;
		color: var(--text-on-accent);
	}
	.shadow {
		position: absolute;
		left: 50%;
		top: 50%;
		width: 14px;
		height: 5px;
		margin: -2px 0 0 -7px;
		border-radius: 50%;
		background: rgba(20, 20, 22, 0.32);
		filter: blur(1.5px);
		pointer-events: none;
		transition:
			transform 220ms var(--ease-out),
			opacity 220ms;
	}
	.shadow.lift {
		transform: scale(0.6);
		opacity: 0.5;
	}
	.coord {
		position: absolute;
		right: 10px;
		bottom: 10px;
		min-height: 32px;
		padding: 0 12px;
		border-radius: var(--radius-pill);
		font-size: 12px;
		font-weight: 600;
		color: var(--text-primary);
		letter-spacing: 0.1px;
	}
	.coord.edit {
		width: 190px;
		background: var(--bg-surface);
		border: 1px solid var(--accent);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 16%, transparent);
		outline: none;
		font-size: 16px;
	}
	.locate {
		position: absolute;
		right: 10px;
		top: 10px;
		width: 44px;
		height: 44px;
		border-radius: 14px;
		display: grid;
		place-items: center;
		color: var(--text-primary);
	}
	.hint {
		position: absolute;
		left: 10px;
		top: 10px;
		padding: 5px 10px;
		border-radius: var(--radius-pill);
		color: var(--text-secondary);
		pointer-events: none;
	}
	.group {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.lab {
		font-size: 12.5px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	.icons {
		display: grid;
		grid-template-columns: repeat(6, minmax(0, 1fr));
		gap: 6px;
	}
	.cell {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
	}
	.cap {
		color: var(--text-muted);
		text-transform: none;
		letter-spacing: 0;
		font-size: 10.5px;
	}
	.tile {
		width: 100%;
		max-width: 56px;
		height: 48px;
		border-radius: 14px;
		display: grid;
		place-items: center;
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-secondary);
		transition:
			transform 120ms var(--ease-out),
			background-color var(--dur-fast),
			border-color var(--dur-fast);
	}
	.tile:active {
		transform: scale(0.94);
	}
	.tile.on {
		background: var(--accent-tint);
		border-color: var(--accent);
		color: var(--accent-ink);
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.who {
		border: 0;
		margin: 0;
		padding: 0;
		min-width: 0;
	}
	.opts {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 8px;
	}
	.opt,
	.person {
		position: relative;
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 48px;
		padding: 0 14px;
		border-radius: 14px;
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-secondary);
		font-weight: 600;
		cursor: pointer;
	}
	.opt.on,
	.person.on {
		background: var(--accent-tint);
		border-color: var(--accent);
		color: var(--accent-ink);
	}
	.opt input,
	.person input {
		accent-color: var(--accent);
		width: 18px;
		height: 18px;
		margin: 0;
	}
	.opt:focus-within,
	.person:focus-within {
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 22%, transparent);
	}
	.people {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.pname {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.warn {
		margin: 0;
		color: var(--warn-text, var(--err-text));
		font-weight: 600;
	}
	.rhead {
		display: flex;
		justify-content: space-between;
		align-items: center;
	}
	.badge {
		min-width: 64px;
		text-align: center;
		padding: 3px 12px;
		border-radius: var(--radius-pill);
		background: var(--accent-tint);
		border: 1px solid var(--accent-border);
		color: var(--accent-ink);
		font-weight: 700;
		font-size: 14px;
	}
	.range {
		-webkit-appearance: none;
		appearance: none;
		width: 100%;
		height: 44px;
		background: transparent;
		cursor: pointer;
		margin: 0;
	}
	.range::-webkit-slider-runnable-track {
		height: 6px;
		border-radius: 3px;
		background: linear-gradient(
			to right,
			var(--accent) var(--pct),
			var(--border-strong) var(--pct)
		);
	}
	.range::-moz-range-track {
		height: 6px;
		border-radius: 3px;
		background: var(--border-strong);
	}
	.range::-moz-range-progress {
		height: 6px;
		border-radius: 3px;
		background: var(--accent);
	}
	.range::-webkit-slider-thumb {
		-webkit-appearance: none;
		width: 28px;
		height: 28px;
		margin-top: -11px;
		border-radius: 50%;
		background: var(--bg-surface);
		border: 2px solid var(--accent);
		box-shadow: var(--shadow-marker);
	}
	.range::-moz-range-thumb {
		width: 24px;
		height: 24px;
		border-radius: 50%;
		background: var(--bg-surface);
		border: 2px solid var(--accent);
		box-shadow: var(--shadow-marker);
	}
	.range:focus-visible {
		outline: none;
	}
	.range:focus-visible::-webkit-slider-thumb {
		box-shadow: 0 0 0 5px color-mix(in srgb, var(--accent) 22%, transparent);
	}
	.ends {
		display: flex;
		justify-content: space-between;
		color: var(--text-muted);
		margin-top: -10px;
		text-transform: none;
		letter-spacing: 0;
		font-size: 11px;
	}
	.note {
		color: var(--text-secondary);
	}
	.err {
		color: var(--err-text);
		font-size: 12.5px;
	}
	.actions {
		display: grid;
		grid-template-columns: 1fr 1.4fr;
		gap: 10px;
		margin-top: 4px;
	}
	@media (prefers-reduced-motion: reduce) {
		.pin,
		.shadow {
			transition: none;
		}
	}
</style>
