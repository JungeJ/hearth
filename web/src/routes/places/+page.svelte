<script lang="ts">
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import PlaceCard from '#lib/places/PlaceCard.svelte';
	import { membersHere, SUMMARY_NOTE, sortPlaces, summaryTitle } from '#lib/places/logic.ts';
	import { fetchPlaces } from '#lib/places/places.ts';
	import Button from '#lib/ui/Button.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { ILLO } from '#lib/ui/illo.ts';
	import Screen from '#lib/ui/Screen.svelte';

	const viewer = $derived(app.self?.last_location ?? null);
	const rows = $derived(sortPlaces(app.fam.places, viewer));

	// Other members may have added places since the snapshot: refresh on open.
	$effect(() => {
		const id = app.family?.id;
		if (!id) return;
		let live = true;
		void fetchPlaces(id).then((p) => {
			if (live && p) app.setPlaces(p);
		});
		return () => (live = false);
	});
</script>

<svelte:head><title>Places · Hearth</title></svelte:head>

<Screen title="Places">
	{#if rows.length === 0}
		<EmptyState svg={ILLO.places} title="No places yet">
			Add Home, School or Work and Hearth tells you when someone arrives or leaves — no need to
			check the map.
		</EmptyState>
		<div class="solo">
			<Button href={resolve('/places/edit')} data-testid="add-place">
				<Icon name="plus" size={20} /> Add a place
			</Button>
		</div>
		<p class="hint t-label">Tip: touch and hold anywhere on the map to drop a place there.</p>
	{:else}
		<div class="summary">
			<div class="txt">
				<strong class="t-title" data-testid="places-summary">{summaryTitle(rows.length)}</strong>
				<span class="t-label note">{SUMMARY_NOTE}</span>
			</div>
			<a class="add" href={resolve('/places/edit')} data-testid="add-place">
				<Icon name="plus" size={18} stroke={2.4} /> Add place
			</a>
		</div>
		<div class="list">
			{#each rows as row (row.place.id)}
				<PlaceCard {row} here={membersHere(row.place.id, app.members)} />
			{/each}
		</div>
		<p class="hint t-label">Tip: touch and hold anywhere on the map to drop a place there.</p>
	{/if}
</Screen>

<style>
	.summary {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 0 4px;
	}
	.txt {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.note {
		color: var(--text-secondary);
	}
	.add {
		flex: none;
		min-height: 44px;
		padding: 0 16px 0 12px;
		border-radius: var(--radius-pill);
		display: inline-flex;
		align-items: center;
		gap: 6px;
		background: var(--accent);
		color: var(--text-on-accent);
		font-weight: 650;
		font-size: 15px;
		box-shadow: 0 8px 20px -8px color-mix(in srgb, var(--accent) 70%, transparent);
		transition: transform 120ms var(--ease-out);
	}
	.add:active {
		transform: scale(0.97);
	}
	.list {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.solo {
		display: flex;
		justify-content: center;
	}
	.hint {
		color: var(--text-muted);
		text-align: center;
		padding: 4px 16px;
	}
</style>
