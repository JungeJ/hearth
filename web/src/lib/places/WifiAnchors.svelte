<script lang="ts">
	import { untrack } from 'svelte';
	import type { Place, PlaceWifi, WifiSuggestion } from '../api/types';
	import { formatSince } from '../format/age';
	import Banner from '../ui/Banner.svelte';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { accessPointsLabel, suggestionMeta, wifiLabel } from './logic';
	import { addWifi, fetchWifi, removeWifi } from './places';

	let { place }: { place: Place } = $props();

	const placeId = untrack(() => place.id);
	const nowSec = () => Math.floor(Date.now() / 1000);

	let anchors = $state<PlaceWifi[]>([]);
	let suggestions = $state<WifiSuggestion[]>([]);
	let loaded = $state(false);
	let failed = $state(false);
	let busy = $state<string | null>(null);
	let error = $state<string | null>(null);

	async function load() {
		const res = await fetchWifi(placeId);
		loaded = true;
		if (!res) {
			failed = true;
			return;
		}
		failed = false;
		anchors = res.wifi;
		suggestions = res.suggestions;
	}
	$effect(() => {
		void load();
	});

	async function add(s: WifiSuggestion) {
		if (busy) return;
		busy = s.suggestion_id;
		error = null;
		const res = await addWifi(placeId, s.suggestion_id);
		busy = null;
		if (!res.ok) {
			error = res.error;
			return;
		}
		anchors = [...anchors, res.value];
		suggestions = suggestions.filter((x) => x.suggestion_id !== s.suggestion_id);
		toasts.show(`${wifiLabel(res.value.label)} now confirms ${place.name}`);
	}

	async function remove(a: PlaceWifi) {
		if (busy) return;
		busy = a.id;
		error = null;
		const res = await removeWifi(placeId, a.id);
		busy = null;
		if (!res.ok) {
			error = res.error;
			return;
		}
		anchors = anchors.filter((x) => x.id !== a.id);
		toasts.show(`${wifiLabel(a.label)} removed`);
		void load();
	}
</script>

<section class="wifi" data-testid="wifi-section" aria-labelledby="wifi-title">
	<div class="head">
		<span class="badge" aria-hidden="true"><Icon name="wifi" size={18} stroke={2.2} /></span>
		<h2 id="wifi-title" class="title">Use Wi-Fi to confirm you’re here</h2>
	</div>
	<p class="note t-label">
		When a phone is on one of these Wi-Fi networks, Hearth knows it’s at {place.name}, even if GPS
		is off or wanders. Only a scrambled network ID is stored, on your own server. iPhones don’t
		always report Wi-Fi, so this helps most on Android — and it never makes things worse. A network
		counts with all its access points (bands, mesh nodes); a new one of the same name seen near {place.name}
		is added automatically.
	</p>

	{#if !loaded}
		<span class="skeleton" style="height:56px;border-radius:14px" aria-label="Loading Wi-Fi"></span>
	{:else if failed}
		<p class="empty t-label" role="status">
			Couldn’t load Wi-Fi networks right now. Reopen this place to try again.
		</p>
	{:else}
		{#if anchors.length}
			<ul class="rows" aria-label="Confirmed networks" data-testid="wifi-anchors">
				{#each anchors as a (a.id)}
					<li class="row">
						<span class="ic on" aria-hidden="true"><Icon name="wifi" size={18} /></span>
						<span class="txt">
							<span class="name">{wifiLabel(a.label)}</span>
							<span class="meta t-label">
								{accessPointsLabel(a.access_points)} · Added {formatSince(a.created_at, nowSec())}
							</span>
						</span>
						<button
							type="button"
							class="act rm"
							aria-label="Remove {wifiLabel(a.label)}"
							disabled={busy === a.id}
							onclick={() => remove(a)}
						>
							<Icon name="trash" size={18} />
						</button>
					</li>
				{/each}
			</ul>
		{/if}

		{#if suggestions.length}
			<span class="sub t-label">Seen here in the last 14 days</span>
			<ul class="rows" aria-label="Suggested networks" data-testid="wifi-suggestions">
				{#each suggestions as s (s.suggestion_id)}
					<li class="row">
						<span class="ic" aria-hidden="true"><Icon name="wifi" size={18} /></span>
						<span class="txt">
							<span class="name">{wifiLabel(s.label)}</span>
							<span class="meta t-label">{suggestionMeta(s, nowSec())}</span>
						</span>
						<button
							type="button"
							class="act add"
							aria-label="Add {wifiLabel(s.label)}"
							disabled={busy === s.suggestion_id}
							onclick={() => add(s)}
						>
							Add
						</button>
					</li>
				{/each}
			</ul>
		{:else if !anchors.length}
			<p class="empty t-label" data-testid="wifi-empty">
				No networks seen here yet. When a family phone is at or near {place.name} on Wi-Fi, its network
				shows up here to add. Settings → Phones shows whether a phone reports Wi-Fi.
			</p>
		{/if}
	{/if}

	{#if error}
		<Banner variant="err" icon="alert" title="Couldn’t change Wi-Fi">{error}</Banner>
	{/if}
</section>

<style>
	.wifi {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding: 14px;
		border-radius: var(--radius-card);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
	}
	.head {
		display: flex;
		align-items: center;
		gap: 10px;
	}
	.badge {
		flex: none;
		width: 34px;
		height: 34px;
		border-radius: 12px;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		border: 1px solid var(--accent-border);
		color: var(--accent-ink);
	}
	.title {
		margin: 0;
		font: var(--type-body-strong);
		font-size: 15.5px;
		color: var(--text-primary);
	}
	.note {
		color: var(--text-secondary);
		margin: 0;
	}
	.sub {
		color: var(--text-muted);
		font-weight: 600;
		margin-top: 2px;
	}
	.empty {
		margin: 0;
		padding: 12px;
		border-radius: 14px;
		background: var(--bg-surface-alt);
		color: var(--text-secondary);
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.row {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 56px;
		padding: 6px 6px 6px 10px;
		border-radius: 14px;
		background: var(--bg-surface-alt);
		border: 1px solid var(--border-subtle);
	}
	.ic {
		flex: none;
		width: 32px;
		height: 32px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-secondary);
	}
	.ic.on {
		background: var(--accent-tint);
		border-color: var(--accent-border);
		color: var(--accent-ink);
	}
	.txt {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.name {
		font-weight: 600;
		font-size: 15px;
		color: var(--text-primary);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.meta {
		color: var(--text-secondary);
	}
	.act {
		flex: none;
		min-width: 44px;
		height: 44px;
		border-radius: var(--radius-pill);
		display: inline-grid;
		place-items: center;
		font-weight: 700;
		font-size: 14px;
		transition:
			transform 120ms var(--ease-out),
			opacity var(--dur-fast);
	}
	.act:active {
		transform: scale(0.95);
	}
	.act:disabled {
		opacity: 0.5;
	}
	.add {
		padding: 0 18px;
		background: var(--accent);
		color: var(--text-on-accent);
	}
	.rm {
		color: var(--text-secondary);
	}
</style>
