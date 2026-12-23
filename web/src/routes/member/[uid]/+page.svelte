<script lang="ts">
	import type { GeoJSONSource, Map as MLMap, Marker } from 'maplibre-gl';
	import type { Feature } from 'geojson';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import { theme } from '#lib/app/theme.svelte.ts';
	import { blockTone, fetchDay, type DayData } from '#lib/app/day.ts';
	import { api } from '#lib/api/client.ts';
	import { formatClock, formatDuration, formatSince } from '#lib/format/age.ts';
	import { battery, firstName, freshness } from '#lib/format/freshness.ts';
	import { formatDistance } from '#lib/format/geo.ts';
	import { dayBounds, lastDays } from '#lib/format/tz.ts';
	import {
		PRUNE_NOTE,
		STEP_MS,
		blockIndexAt,
		dayLabel,
		emptyDayTitle,
		gapLabel,
		nextStop,
		replayCursor,
		replayPlan,
		replayStops,
		scrubPosition,
		splitTrail,
		stepDay,
		timelineRows,
		type Speed
	} from '#lib/member/logic.ts';
	import Banner from '#lib/ui/Banner.svelte';
	import Button from '#lib/ui/Button.svelte';
	import { toasts } from '#lib/ui/toast.svelte.ts';
	import MapCanvas from '#lib/map/MapCanvas.svelte';
	import { DEFAULT_CENTER, MEMBER_ZOOM } from '#lib/map/config.ts';
	import type { Engine } from '#lib/map/load.ts';
	import { mapColors } from '#lib/map/style.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import BatteryPill from '#lib/ui/BatteryPill.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import FreshnessChip from '#lib/ui/FreshnessChip.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import type { IconName } from '#lib/ui/icons.ts';
	import { ILLO } from '#lib/ui/illo.ts';
	import TimelineBar from '#lib/ui/TimelineBar.svelte';

	const uid = $derived(page.params.uid ?? '');
	const diagHref = $derived(`${resolve('/settings/diagnostics')}?uid=${uid}`);
	const member = $derived(app.fam.members[uid] ?? null);
	const tz = $derived(member?.user.tz || undefined);
	const f = $derived(member ? freshness(member, app.now, tz) : null);
	const b = $derived(
		member
			? battery(member.battery_pct, member.battery_charging, app.family?.battery_alert_pct ?? 15)
			: null
	);
	const days = $derived(lastDays(app.now, 7, tz));
	let date = $state('');
	$effect(() => {
		if (!date || !days.includes(date)) date = days[days.length - 1];
	});
	const isToday = $derived(date === days[days.length - 1]);

	let day = $state<DayData | null>(null);
	let loading = $state(true);
	let failed = $state(false);
	let cursor = $state<number | null>(null);
	let playing = $state(false);
	let speed = $state<Speed>(1);

	$effect(() => {
		const d = date;
		const id = uid;
		if (!d || !id) return;
		loading = true;
		failed = false;
		stop();
		fetchDay(id, d, tz)
			.then((res) => {
				if (date !== d || uid !== id) return;
				day = res;
				cursor = res.points.length ? res.points[res.points.length - 1].recorded_at : null;
			})
			.catch(() => (failed = true))
			.finally(() => (loading = false));
	});

	const points = $derived(day?.points ?? []);
	const rangeMin = $derived(points.length ? points[0].recorded_at : (day?.start ?? 0));
	const rangeMax = $derived(
		points.length ? points[points.length - 1].recorded_at : (day?.end ?? 1)
	);
	const scrubPos = $derived(cursor == null ? null : scrubPosition(points, cursor));
	const activeBlock = $derived(day && cursor != null ? blockIndexAt(day.blocks, cursor) : -1);
	const rows = $derived(day ? timelineRows(day.blocks, points, app.now, isToday) : []);
	const paused = $derived(!!member && (member.sharing_paused || member.state === 'paused'));
	const stale = $derived(!!f && (f.state === 'stale' || f.state === 'offline'));

	// ---- map
	let map: MLMap | null = null;
	let engine: Engine | null = null;
	let scrub: Marker | null = null;

	function onready(m: MLMap, e: Engine) {
		map = m;
		engine = e;
		const pins = new e.PlacePins(e.ml, m);
		pins.update(
			app.fam.places.map((p) => ({ id: p.id, name: p.name, icon: p.icon, lat: p.lat, lon: p.lon }))
		);
		m.on('style.load', drawTrail);
		if (m.isStyleLoaded()) drawTrail();
	}

	const line = (pts: { lat: number; lon: number }[]): Feature => ({
		type: 'Feature',
		properties: {},
		geometry: { type: 'LineString', coordinates: pts.map((p) => [p.lon, p.lat]) }
	});

	/** Past of the scrubbed time at full strength, the rest as a dimmed dashed preview. */
	function trailData() {
		const s = splitTrail(points, cursor);
		return { done: line(s.done), future: line(s.future) };
	}

	function drawTrail() {
		if (!map) return;
		const c = mapColors(theme.mode);
		const accent = theme.mode === 'dark' ? '240, 138, 82' : '232, 112, 58';
		const minA = theme.mode === 'dark' ? 0.25 : 0.22;
		const src = map.getSource<GeoJSONSource>('hearth-trail');
		const data = trailData();
		if (!src) {
			map.addSource('hearth-trail', { type: 'geojson', data: data.done, lineMetrics: true });
			map.addSource('hearth-trail-future', { type: 'geojson', data: data.future });
			map.addLayer({
				id: 'hearth-trail-casing',
				type: 'line',
				source: 'hearth-trail',
				layout: { 'line-cap': 'round', 'line-join': 'round' },
				paint: { 'line-color': c['label-halo'], 'line-width': 8, 'line-opacity': 0.9 }
			});
			map.addLayer({
				id: 'hearth-trail-future',
				type: 'line',
				source: 'hearth-trail-future',
				layout: { 'line-cap': 'butt', 'line-join': 'round' },
				paint: {
					'line-width': 3,
					'line-color': `rgb(${accent})`,
					'line-opacity': 0.18,
					'line-dasharray': [2, 2]
				}
			});
			map.addLayer({
				id: 'hearth-trail',
				type: 'line',
				source: 'hearth-trail',
				layout: { 'line-cap': 'round', 'line-join': 'round' },
				paint: { 'line-width': 4.5, 'line-color': `rgb(${accent})` }
			});
		} else {
			void src.setData(data.done);
			void map.getSource<GeoJSONSource>('hearth-trail-future')?.setData(data.future);
		}
		map.setPaintProperty('hearth-trail-casing', 'line-color', c['label-halo']);
		map.setPaintProperty('hearth-trail', 'line-gradient', [
			'interpolate',
			['linear'],
			['line-progress'],
			0,
			`rgba(${accent}, ${minA})`,
			1,
			`rgba(${accent}, 1)`
		]);
	}

	let fittedFor = '';
	$effect(() => {
		// Redraw + fit when the day's points change.
		void points;
		void theme.mode;
		if (!map || !engine) return;
		if (map.getSource('hearth-trail')) drawTrail();
		const key = `${uid}|${date}|${points.length}`;
		if (fittedFor === key) return;
		fittedFor = key;
		if (points.length >= 2) {
			let [w, s, e, n] = [180, 90, -180, -90];
			for (const p of points) {
				w = Math.min(w, p.lon);
				e = Math.max(e, p.lon);
				s = Math.min(s, p.lat);
				n = Math.max(n, p.lat);
			}
			map.fitBounds(
				[
					[w, s],
					[e, n]
				],
				{
					padding: { top: 64, bottom: 44, left: 36, right: 36 },
					maxZoom: 16,
					duration: theme.reducedMotion ? 0 : 600
				}
			);
		} else {
			const loc = points[0] ?? member?.last_location;
			if (loc) map.jumpTo({ center: [loc.lon, loc.lat], zoom: MEMBER_ZOOM });
		}
	});

	// Marker + trail follow the scrubbed time (coalesced to one update per frame while dragging).
	let frame = 0;
	$effect(() => {
		const p = scrubPos;
		void cursor;
		if (!map || !engine) return;
		if (!p) {
			scrub?.remove();
			scrub = null;
			return;
		}
		if (!scrub) {
			const el = document.createElement('div');
			el.className = 'hscrub';
			scrub = new engine.ml.Marker({ element: el, anchor: 'center' });
			scrub.setLngLat([p.lon, p.lat]).addTo(map);
		} else scrub.setLngLat([p.lon, p.lat]);
		cancelAnimationFrame(frame);
		frame = requestAnimationFrame(() => {
			if (!map?.getSource('hearth-trail')) return;
			const d = trailData();
			void map.getSource<GeoJSONSource>('hearth-trail')?.setData(d.done);
			void map.getSource<GeoJSONSource>('hearth-trail-future')?.setData(d.future);
		});
	});

	// ---- replay
	let raf = 0;
	let stepTimer: ReturnType<typeof setInterval> | undefined;
	function play() {
		if (points.length < 2) return;
		const plan = replayPlan(cursor, rangeMin, rangeMax, speed);
		playing = true;
		if (theme.reducedMotion) {
			// Reduced motion: step from visit to visit, no continuous drawing.
			const stops = replayStops(day?.blocks ?? [], rangeMin, rangeMax);
			cursor = plan.from;
			stepTimer = setInterval(() => {
				const n = nextStop(stops, cursor);
				if (n == null) return stop();
				cursor = n;
			}, STEP_MS);
			return;
		}
		cursor = plan.from;
		const t0 = performance.now();
		const step = (t: number) => {
			const r = replayCursor(plan, rangeMax, t - t0);
			cursor = r.cursor;
			if (!r.done && playing) raf = requestAnimationFrame(step);
			else stop();
		};
		raf = requestAnimationFrame(step);
	}
	function stop() {
		cancelAnimationFrame(raf);
		clearInterval(stepTimer);
		playing = false;
	}
	$effect(() => stop);

	function tick() {
		// Subtle selection tick when the scrub crosses into a new block (Android; iOS ignores it).
		navigator.vibrate?.(6);
	}
	let lastBlock = -1;
	$effect(() => {
		const i = activeBlock;
		if (i !== lastBlock && lastBlock !== -1 && i !== -1 && !playing) tick();
		lastBlock = i;
	});

	// ---- day strip
	let stripEl = $state<HTMLElement>();
	$effect(() => {
		void date;
		const el = stripEl;
		const on = el?.querySelector<HTMLElement>('button.on');
		if (el && on) el.scrollLeft = on.offsetLeft - (el.clientWidth - on.offsetWidth) / 2;
	});

	async function exportGpx() {
		if (!day) return;
		const [from, to] = dayBounds(date, tz);
		const { data, error } = await api.GET('/members/{uid}/export', {
			params: { path: { uid }, query: { format: 'gpx', from, to } },
			parseAs: 'blob'
		});
		if (error || !data) {
			toasts.show('Could not export — check your connection and try again');
			return;
		}
		const url = URL.createObjectURL(data);
		const a = document.createElement('a');
		a.href = url;
		a.download = `${(member?.user.display_name ?? 'member').replace(/\s+/g, '-')}-${date}.gpx`;
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 2000);
	}

	const ICONS = new Set(['home', 'school', 'work', 'gym', 'shop', 'pin']);
	const blockIcon = (icon?: string): IconName =>
		(icon && ICONS.has(icon) ? icon : 'pin') as IconName;

	// iOS-style nav bar: hairline + stronger glass only once content scrolls under it.
	let scrolled = $state(false);
	function watchTop(el: HTMLElement) {
		const io = new IntersectionObserver(([e]) => (scrolled = !e.isIntersecting));
		io.observe(el);
		return () => io.disconnect();
	}

	function back() {
		if (history.length > 1) history.back();
		else void goto(resolve('/'));
	}
</script>

<svelte:head><title>{member?.user.display_name ?? 'Member'} · Hearth</title></svelte:head>

<div class="detail">
	<div class="top-sentinel" {@attach watchTop}></div>
	<header class="bar" class:scrolled>
		<button type="button" class="back" onclick={back} aria-label="Back to map">
			<Icon name="back" size={24} stroke={2.4} /><span>Map</span>
		</button>
		{#if member}<h1 class="t-title">{member.user.display_name}</h1>{/if}
		<button
			type="button"
			class="export"
			onclick={exportGpx}
			disabled={!day || points.length === 0}
			aria-label="Export this day as GPX"
			data-testid="export-gpx"
		>
			<Icon name="share" size={20} />
		</button>
	</header>

	{#if member && f && b}
		<section class="who">
			<Avatar
				name={member.user.display_name}
				color={member.user.avatar_color}
				photo={app.avatarUrl(member)}
				size={56}
				state={f.state}
			/>
			<div class="chips">
				<FreshnessChip {f} />
				<div class="row">
					<BatteryPill {b} />
					{#if tz && tz !== Intl.DateTimeFormat().resolvedOptions().timeZone}
						<span class="tz t-label">{tz}</span>
					{/if}
				</div>
			</div>
		</section>
		{#if paused}
			<Banner variant="warn" icon="pause" title="Sharing paused">
				{firstName(member.user.display_name)} has paused sharing. The trail below ends where it stopped.
			</Banner>
		{:else if stale && f.ageSec != null}
			<Banner variant="warn" icon="clock" title="No recent updates">
				Last heard from {firstName(member.user.display_name)}
				{formatSince(member.last_location?.recorded_at ?? member.last_seen_at, app.now, tz)}. The
				phone may be off, offline or have OwnTracks closed.
			</Banner>
		{/if}
	{/if}

	<section class="mapcard">
		<MapCanvas
			center={member?.last_location
				? [member.last_location.lon, member.last_location.lat]
				: DEFAULT_CENTER}
			zoom={MEMBER_ZOOM}
			label="Trail map"
			{onready}
		/>
		{#if !loading && points.length === 0}
			<div class="mapempty t-label">No trail recorded {isToday ? 'yet today' : 'on this day'}</div>
		{/if}
	</section>

	<section class="dock">
		<div class="dockrow">
			<button
				type="button"
				class="play"
				data-testid="replay"
				disabled={points.length < 2}
				onclick={() => (playing ? stop() : play())}
				aria-label={playing ? 'Pause replay' : 'Replay trail'}
			>
				<Icon name={playing ? 'pause-solid' : 'play'} size={18} stroke={0} fill />
				<span>{playing ? 'Pause' : 'Replay'}</span>
			</button>
			<div class="time">
				<span class="t-micro">Scrub time</span>
				<strong class="tabular" data-testid="scrub-time">
					{cursor != null ? formatClock(cursor, tz) : '—'}
				</strong>
			</div>
			<button
				type="button"
				class="speed tabular"
				data-testid="replay-speed"
				onclick={() => {
					speed = speed === 1 ? 2 : 1;
					if (playing) {
						stop();
						play();
					}
				}}
				aria-label="Replay speed {speed}×"
			>
				{speed}×
			</button>
		</div>
		<input
			class="scrubber"
			type="range"
			min={rangeMin}
			max={rangeMax}
			step="30"
			value={cursor ?? rangeMax}
			disabled={points.length < 2}
			aria-label="Time of day"
			oninput={(e) => {
				stop();
				cursor = Number(e.currentTarget.value);
			}}
			style:--fill="{points.length > 1 && cursor != null
				? ((cursor - rangeMin) / Math.max(1, rangeMax - rangeMin)) * 100
				: 100}%"
		/>
		{#if day}
			<TimelineBar
				blocks={day.blocks}
				start={day.start}
				end={day.end}
				now={isToday ? app.now : null}
				{cursor}
			/>
		{:else}
			<div class="skeleton" style="height:26px"></div>
		{/if}
	</section>

	<div class="daybar">
		<button
			type="button"
			class="step"
			aria-label="Previous day"
			disabled={date === days[0]}
			onclick={() => (date = stepDay(days, date, -1))}
		>
			<Icon name="back" size={20} />
		</button>
		<nav class="days" aria-label="Day" bind:this={stripEl}>
			{#each days as d, i (d)}
				<button
					type="button"
					class:on={d === date}
					aria-pressed={d === date}
					onclick={() => (date = d)}
				>
					{dayLabel(d, i === days.length - 1)}
				</button>
			{/each}
		</nav>
		<button
			type="button"
			class="step"
			aria-label="Next day"
			disabled={isToday}
			onclick={() => (date = stepDay(days, date, 1))}
		>
			<Icon name="forward" size={20} />
		</button>
	</div>

	{#if loading && !day}
		<div class="stats">
			<div class="stat skeleton" style="height:96px"></div>
			<div class="stat skeleton" style="height:96px"></div>
		</div>
		<div class="skeleton" style="height:220px;border-radius:16px"></div>
	{:else if failed}
		<EmptyState svg={ILLO.timeline} title="Can’t load this day">
			The server isn’t reachable right now. The live map still shows the last known location.
		</EmptyState>
	{:else if day}
		<div class="stats">
			<div class="stat" data-testid="stat-places">
				<span class="t-micro">At places {isToday ? 'today' : ''}</span>
				<strong class="tabular">{formatDuration(day.stats.atPlacesSec)}</strong>
				<span class="hint">
					{day.stats.placesVisited} place{day.stats.placesVisited === 1 ? '' : 's'} visited
				</span>
			</div>
			<div class="stat" data-testid="stat-distance">
				<span class="t-micro">Distance travelled</span>
				<strong class="tabular">{formatDistance(day.stats.distanceM)}</strong>
				<span class="hint">{day.stats.trips} trip{day.stats.trips === 1 ? '' : 's'} recorded</span>
			</div>
		</div>

		{#if rows.length === 0 && points.length === 0}
			<EmptyState svg={ILLO.timeline} title={emptyDayTitle(date, isToday)}>
				{PRUNE_NOTE}
			</EmptyState>
		{:else if rows.length === 0}
			<EmptyState svg={ILLO.timeline} title="No visits recorded">
				{firstName(member?.user.display_name ?? 'This member')} has no place visits on this day yet.
			</EmptyState>
		{:else}
			<h2 class="t-micro section">Timeline{tz ? ` (${tz})` : ''}</h2>
			<ol class="blocks" data-testid="timeline">
				{#each rows as r (r.from + r.kind)}
					{#if r.kind === 'gap'}
						<li class="gap" data-tone="gap" data-kind="gap">
							<span class="bic"><Icon name="pause" size={18} /></span>
							<span class="btxt">
								<strong>{gapLabel(r.from, r.to)}</strong>
								<span class="t-label tabular">
									{formatClock(r.from, tz)} – {formatClock(r.to, tz)}
								</span>
							</span>
						</li>
					{:else}
						{@const bi = day.blocks.indexOf(r.block)}
						<li
							class:active={bi === activeBlock}
							data-tone={blockTone(r.block)}
							data-kind={r.kind}
							data-block={bi}
						>
							<span class="bic">
								<Icon name={r.block.place ? blockIcon(r.block.place.icon) : 'route'} size={18} />
							</span>
							<span class="btxt">
								<strong>
									{r.kind === 'stay'
										? r.block.place?.name
										: r.distanceM > 0
											? `Moving (${formatDistance(r.distanceM)})`
											: 'Moving'}
								</strong>
								<span class="t-label tabular">
									{formatClock(r.from, tz)} – {r.open ? 'now' : formatClock(r.to, tz)}
								</span>
							</span>
							<span class="dur tabular">
								{formatDuration((r.open ? app.now : r.to) - r.from)}
								{#if r.open}<span class="live" role="img" aria-label="ongoing"></span>{/if}
							</span>
						</li>
					{/if}
				{/each}
			</ol>
		{/if}
	{/if}

	{#if member}
		<Button variant="tonal" href={diagHref} data-testid="open-diagnostics">
			<Icon name="phone" size={18} /> Phone diagnostics
		</Button>
	{/if}
</div>

<style>
	.detail {
		max-width: 680px;
		margin: 0 auto;
		padding: 0 max(16px, env(safe-area-inset-right)) 32px max(16px, env(safe-area-inset-left));
		display: flex;
		flex-direction: column;
		gap: 14px;
	}
	.bar {
		position: sticky;
		top: 0;
		z-index: 5;
		display: grid;
		grid-template-columns: 1fr auto 1fr;
		align-items: center;
		margin: 0 -16px;
		padding: calc(env(safe-area-inset-top) + 4px) 8px 4px;
		min-height: calc(env(safe-area-inset-top) + 52px);
		background: color-mix(in srgb, var(--bg-canvas) 88%, transparent);
		-webkit-backdrop-filter: saturate(1.6) blur(18px);
		backdrop-filter: saturate(1.6) blur(18px);
		transition:
			box-shadow var(--dur-fast) linear,
			background-color var(--dur-fast) linear;
	}
	.bar.scrolled {
		background: color-mix(in srgb, var(--bg-canvas) 72%, transparent);
		box-shadow: 0 0.5px 0 var(--border-strong, var(--border-subtle));
	}
	.top-sentinel {
		height: 1px;
		margin-bottom: -15px;
	}
	.bar h1 {
		text-align: center;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		font-size: 17px;
	}
	.back {
		justify-self: start;
		display: inline-flex;
		align-items: center;
		gap: 0;
		height: 44px;
		padding: 0 8px 0 0;
		color: var(--accent-ink);
		font-size: 16px;
		font-weight: 500;
	}
	.who {
		display: flex;
		gap: 14px;
		align-items: center;
	}
	.chips {
		display: flex;
		flex-direction: column;
		gap: 6px;
		min-width: 0;
	}
	.chips .row {
		display: flex;
		gap: 6px;
		align-items: center;
	}
	.tz {
		padding: 3px 8px;
		border-radius: 999px;
		background: var(--accent-tint);
		color: var(--accent-ink);
	}
	.mapcard {
		position: relative;
		height: 260px;
		border-radius: 20px;
		overflow: hidden;
		border: 1px solid var(--border-subtle);
		isolation: isolate;
	}
	.mapempty {
		position: absolute;
		left: 50%;
		bottom: 12px;
		transform: translateX(-50%);
		padding: 6px 12px;
		border-radius: 999px;
		background: var(--bg-glass);
		border: 1px solid var(--border-subtle);
		color: var(--text-secondary);
		white-space: nowrap;
	}
	.dock {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding: 14px;
		border-radius: var(--radius-card);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
	}
	.dockrow {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.play {
		height: 44px;
		padding: 0 16px 0 14px;
		border-radius: var(--radius-pill);
		background: var(--accent-tint);
		color: var(--accent-ink);
		border: 1px solid var(--accent-border);
		display: inline-flex;
		align-items: center;
		gap: 8px;
		font-weight: 650;
	}
	.play:disabled {
		opacity: 0.5;
	}
	.time {
		flex: 1;
		display: flex;
		flex-direction: column;
	}
	.time .t-micro {
		color: var(--text-muted);
		font-size: 10px;
	}
	.time strong {
		font-size: 18px;
		font-weight: 700;
	}
	.speed {
		height: 36px;
		min-width: 48px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		font-weight: 700;
		font-size: 13px;
	}
	.scrubber {
		-webkit-appearance: none;
		appearance: none;
		width: 100%;
		height: 32px;
		background: transparent;
		touch-action: pan-y;
	}
	.scrubber::-webkit-slider-runnable-track {
		height: 6px;
		border-radius: 3px;
		background: linear-gradient(
			to right,
			var(--accent) var(--fill),
			var(--border-strong) var(--fill)
		);
	}
	.scrubber::-moz-range-track {
		height: 6px;
		border-radius: 3px;
		background: linear-gradient(
			to right,
			var(--accent) var(--fill),
			var(--border-strong) var(--fill)
		);
	}
	.scrubber::-webkit-slider-thumb {
		-webkit-appearance: none;
		width: 26px;
		height: 26px;
		margin-top: -10px;
		border-radius: 50%;
		background: var(--bg-surface);
		border: 4px solid var(--accent);
		box-shadow: var(--shadow-marker);
	}
	.scrubber::-moz-range-thumb {
		width: 18px;
		height: 18px;
		border-radius: 50%;
		background: var(--bg-surface);
		border: 4px solid var(--accent);
	}
	.daybar {
		display: flex;
		align-items: center;
		gap: 4px;
		margin: 0 -8px;
	}
	.step {
		flex: none;
		width: 36px;
		height: 44px;
		display: grid;
		place-items: center;
		color: var(--text-secondary);
	}
	.step:disabled {
		opacity: 0.3;
	}
	.export {
		justify-self: end;
		width: 44px;
		height: 44px;
		display: grid;
		place-items: center;
		color: var(--accent-ink);
	}
	.export:disabled {
		opacity: 0.35;
	}
	.days {
		position: relative;
		flex: 1;
		min-width: 0;
		display: flex;
		gap: 8px;
		overflow-x: auto;
		scrollbar-width: none;
		padding: 0 4px;
	}
	.days::-webkit-scrollbar {
		display: none;
	}
	.days button {
		flex: none;
		height: 44px;
		padding: 0 14px;
		border-radius: var(--radius-pill);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface);
		font-weight: 600;
		font-size: 13.5px;
		color: var(--text-secondary);
	}
	.days button.on {
		background: var(--text-primary);
		color: var(--bg-surface);
		border-color: var(--text-primary);
	}
	.stats {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
	.stat {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: 14px 16px;
		border-radius: var(--radius-card);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
	}
	.stat .t-micro {
		color: var(--text-secondary);
		font-size: 10.5px;
	}
	.stat strong {
		font: var(--type-headline);
		font-weight: 700;
		margin-top: 2px;
	}
	.hint {
		font-size: 12px;
		color: var(--text-muted);
	}
	.section {
		color: var(--text-secondary);
		padding: 4px 4px 0;
	}
	.blocks {
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: 4px;
		padding: 6px;
		border-radius: var(--radius-card);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
	}
	.blocks li {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px;
		border-radius: 12px;
		border: 1px solid transparent;
		transition: background-color var(--dur-fast);
	}
	.blocks li.active {
		background: var(--accent-tint);
		border-color: var(--accent-border);
	}
	.bic {
		--c: var(--tl-other);
		flex: none;
		width: 40px;
		height: 40px;
		border-radius: 12px;
		display: grid;
		place-items: center;
		color: var(--c);
		background: color-mix(in srgb, var(--c) 14%, transparent);
	}
	[data-tone='home'] .bic {
		--c: var(--tl-home);
	}
	[data-tone='routine'] .bic {
		--c: var(--tl-routine);
	}
	[data-tone='gap'] .bic {
		--c: var(--warn);
		background: var(--warn-tint);
	}
	.blocks li.gap strong {
		color: var(--text-secondary);
		font-weight: 600;
	}
	[data-tone='transit'] .bic {
		--c: var(--text-secondary);
		background: var(--bg-surface-alt);
	}
	.btxt {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.btxt .t-label {
		color: var(--text-secondary);
	}
	.dur {
		font-weight: 700;
		font-size: 14px;
		display: inline-flex;
		align-items: center;
		gap: 6px;
	}
	.live {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--ok);
		box-shadow: 0 0 0 3px var(--ok-tint);
	}
</style>
