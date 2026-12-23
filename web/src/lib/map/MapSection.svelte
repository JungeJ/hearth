<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { app } from '../app/app.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import { toasts } from '../ui/toast.svelte';
	import '../settings/settings.css';
	import {
		areaNames,
		cancelDownload,
		estimateTotal,
		fetchPrivateMap,
		formatBytes,
		formatDate,
		initialSelection,
		mapSummary,
		progressPct,
		removePrivateMap,
		startDownload,
		toggleArea,
		type PrivateMapStatus
	} from './privateMapApi';
	import type { MapSource } from './source';
	import { mapSource } from './source.svelte';

	// Only the server admin may download, cancel or delete the private map (every member can still
	// pick Online/Private once one exists).
	const owner = $derived(app.isAdmin);
	let status = $state<PrivateMapStatus | null>(null);
	let selected = $state<string[]>([]);
	let picked = false; // the user (or the first load) has chosen the selection
	let busy = $state(false);
	let confirmRemove = $state(false);
	let error = $state<string | null>(null);

	onMount(() => {
		void mapSource.load(true);
		return () => clearInterval(timer);
	});

	async function refresh() {
		const s = await fetchPrivateMap();
		if (!s) return;
		const was = status?.job.state;
		status = s;
		if (!picked) {
			selected = initialSelection(s);
			picked = true;
		}
		if (was === 'running' && s.job.state !== 'running') {
			// The map changed on the server: refresh /config so Online/Private appears without reload.
			await mapSource.load(true);
			if (s.job.state === 'done') toasts.show('Private map ready');
		}
	}

	$effect(() => {
		if (owner) untrack(() => void refresh());
	});

	// Poll every 2 s while a download runs (and only while this card is on screen).
	let timer: ReturnType<typeof setInterval> | undefined;
	const running = $derived(status?.job.state === 'running');
	$effect(() => {
		clearInterval(timer);
		if (running) timer = setInterval(() => untrack(() => void refresh()), 2000);
		return () => clearInterval(timer);
	});

	const updated = $derived(formatDate(mapSource.info.updatedAt ?? status?.updated_at ?? null));
	const names = $derived(status?.available ? areaNames(status.catalogue, status.areas) : '');
	const has = $derived(mapSource.info.available || !!status?.available);
	const summary = $derived(has ? mapSummary(names, updated) : null);
	const total = $derived(status ? estimateTotal(status.catalogue, selected) : 0);
	const pct = $derived(status ? progressPct(status.job.done_bytes, status.job.total_bytes) : 0);
	const failed = $derived(status?.job.state === 'failed');

	const options = $derived<{ v: MapSource; title: string; sub: string }[]>([
		{ v: 'online', title: 'Online map', sub: 'Whole world, via OpenFreeMap' },
		{
			v: 'private',
			title: 'Private map',
			sub: 'From your Hearth server — only the areas it downloaded'
		}
	]);
	const rows = $derived(options.filter((o) => o.v === 'online' || mapSource.info.available));
	const show = $derived(rows.length > 1 || owner);

	async function download() {
		if (!selected.length) return;
		busy = true;
		error = null;
		const r = await startDownload(selected);
		busy = false;
		if (!r.ok && r.status !== 409) {
			error = r.message ?? 'Could not start the download — check your connection and try again.';
			return;
		}
		await refresh();
	}

	async function cancel() {
		busy = true;
		await cancelDownload();
		busy = false;
		await refresh();
	}

	async function remove() {
		busy = true;
		const r = await removePrivateMap();
		busy = false;
		confirmRemove = false;
		if (!r.ok) {
			toasts.show('Could not remove the private map — try again.');
			return;
		}
		picked = false;
		await Promise.all([refresh(), mapSource.load(true)]);
		toasts.show('Private map removed');
	}
</script>

{#if show}
	<h2 class="t-micro sg-head">Map</h2>
	<section class="sg" aria-label="Map" data-testid="map-section">
		{#if rows.length > 1}
			<div role="radiogroup" aria-label="Map source" style="display:contents">
				{#each rows as o (o.v)}
					<button
						type="button"
						role="radio"
						class="sr link"
						aria-checked={mapSource.effective === o.v}
						data-testid={`map-source-${o.v}`}
						onclick={() => mapSource.set(o.v)}
					>
						<span class="sl">
							<Icon name={o.v === 'private' ? 'server' : 'globe'} size={20} />
							<span class="stack">
								<span>{o.title}</span>
								<span class="t-label sub">{o.sub}</span>
							</span>
						</span>
						{#if mapSource.effective === o.v}<Icon name="check" size={20} />{/if}
					</button>
				{/each}
			</div>
		{/if}
		{#if summary}
			<div class="sr">
				<span class="t-label sub" data-testid="map-summary">{summary}</span>
			</div>
		{/if}

		{#if owner && status}
			<div class="sr col" data-testid="map-manage">
				<span class="sl"><Icon name="server" size={20} /> Private map download</span>
				<p class="t-label sub note">
					The private map is downloaded once to your Hearth server. Phones that choose it then
					contact no outside map service. It only covers the areas you choose; elsewhere the map is
					blank. The download itself contacts Protomaps once.
				</p>

				{#if running}
					<div class="prog" data-testid="map-progress">
						<div
							class="bar"
							role="progressbar"
							aria-label="Downloading private map"
							aria-valuemin={0}
							aria-valuemax={100}
							aria-valuenow={pct}
							aria-valuetext="{pct}%, {formatBytes(status.job.done_bytes)} of {formatBytes(
								status.job.total_bytes
							)}"
						>
							<span class="fill" style:width="{pct}%"></span>
						</div>
						<span class="t-label sub" aria-hidden="true">
							{pct}% · {formatBytes(status.job.done_bytes)} of {formatBytes(status.job.total_bytes)}
						</span>
					</div>
					<Button variant="tonal" {busy} onclick={cancel} data-testid="map-cancel">Cancel</Button>
				{:else}
					<fieldset class="areas">
						<legend class="t-label sub">Areas to download</legend>
						{#each status.catalogue as a (a.id)}
							<label class="area">
								<input
									type="checkbox"
									checked={selected.includes(a.id)}
									data-testid={`map-area-${a.id}`}
									onchange={() => {
										selected = toggleArea(selected, a.id);
										picked = true;
									}}
								/>
								<span class="an">{a.name}</span>
								<span class="t-label sub">~{formatBytes(a.est_bytes)}</span>
							</label>
						{/each}
					</fieldset>
					<span class="t-label sub" data-testid="map-estimate">
						{selected.length ? `About ${formatBytes(total)} in total` : 'Choose at least one area'}
					</span>
					{#if failed}
						<p class="t-label err" role="alert" data-testid="map-error">
							The download failed{status.job.error ? `: ${status.job.error}` : ''}.
						</p>
					{/if}
					{#if error}<p class="t-label err" role="alert">{error}</p>{/if}
					<Button {busy} disabled={!selected.length} onclick={download} data-testid="map-download">
						{failed ? 'Retry' : status.available ? 'Update' : 'Download'}
					</Button>
					{#if status.available}
						<Button variant="ghost" onclick={() => (confirmRemove = true)} data-testid="map-remove">
							Remove private map
						</Button>
					{/if}
				{/if}
			</div>
		{/if}
	</section>

	<Sheet
		open={confirmRemove}
		title="Remove the private map?"
		onclose={() => (confirmRemove = false)}
		data-testid="map-remove-sheet"
	>
		<p>
			The downloaded map is deleted from your Hearth server. Phones using it switch back to the
			online map. You can download it again at any time.
		</p>
		{#snippet actions()}
			<Button variant="danger" {busy} onclick={remove} data-testid="map-remove-confirm">
				Remove
			</Button>
			<Button variant="ghost" onclick={() => (confirmRemove = false)}>Cancel</Button>
		{/snippet}
	</Sheet>
{/if}

<style>
	.note {
		margin: 0;
	}
	.areas {
		border: 0;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}
	.areas legend {
		padding: 0 0 4px;
	}
	.area {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 44px;
	}
	.area input {
		width: 22px;
		height: 22px;
		accent-color: var(--accent);
		flex: none;
	}
	.an {
		flex: 1;
		min-width: 0;
	}
	.prog {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.bar {
		height: 8px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		overflow: hidden;
	}
	.fill {
		display: block;
		height: 100%;
		background: var(--accent);
		border-radius: inherit;
		transition: width 300ms var(--ease-out);
	}
	.err {
		color: var(--err-text);
		margin: 0;
	}
</style>
