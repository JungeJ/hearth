<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { Member } from '../api/types';
	import { app } from '../app/app.svelte';
	import { isoDate } from '../format/age';
	import Avatar from '../ui/Avatar.svelte';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import {
		audienceLine,
		dwellBars,
		dwellSummary,
		editorQuery,
		hereCopy,
		placeIcon,
		radiusLine,
		type DwellBar,
		type PlaceRow
	} from './logic';
	import { deletePlace, fetchStats } from './places';

	let { row, here }: { row: PlaceRow; here: Member[] } = $props();

	const place = $derived(row.place);
	const audience = $derived(audienceLine(place, app.members, app.selfId));
	let bars = $state<DwellBar[] | null>(null);
	let confirming = $state(false);
	let busy = $state(false);

	const date = $derived(isoDate(app.now));
	const hereKey = $derived(here.map((m) => m.user.id).join(','));

	// Today's dwell per member; refreshed when the day changes or someone arrives/leaves.
	$effect(() => {
		void date;
		void hereKey;
		const id = place.id;
		let live = true;
		void fetchStats(id, date).then((m) => {
			if (live && m) bars = dwellBars(m);
		});
		return () => (live = false);
	});

	function colorOf(uid: string): string {
		return app.fam.members[uid]?.user.avatar_color ?? 'var(--accent)';
	}

	function edit() {
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved below
		void goto(`${resolve('/places/edit')}${editorQuery({ id: place.id })}`);
	}

	async function remove() {
		busy = true;
		const res = await deletePlace(place.id);
		busy = false;
		if (res.ok) {
			app.setPlaces(app.fam.places.filter((p) => p.id !== place.id));
			toasts.show(`${place.name} was deleted`);
		} else {
			confirming = false;
			toasts.show(res.error);
		}
	}
</script>

<article class="card" aria-label={place.name} data-testid="place-card">
	<header class="head">
		<span class="badge" aria-hidden="true"><Icon name={placeIcon(place.icon)} size={22} /></span>
		<div class="title">
			<h2 class="t-title name">{place.name}</h2>
			<span class="pill tabular" data-testid="place-radius">
				{radiusLine(place.radius_m, row.distanceM)}
			</span>
			{#if audience}
				<span class="aud t-label" data-testid="place-audience">{audience}</span>
			{/if}
		</div>
	</header>

	<div class="here" class:empty={here.length === 0}>
		{#if here.length}
			<span class="stack" aria-hidden="true">
				{#each here.slice(0, 4) as m (m.user.id)}
					<Avatar
						name={m.user.display_name}
						color={m.user.avatar_color}
						size={28}
						photo={app.avatarUrl(m)}
						showDot={false}
					/>
				{/each}
			</span>
		{:else}
			<span class="stack none" aria-hidden="true"><Icon name="family" size={16} /></span>
		{/if}
		<span class="copy" data-testid="place-here">{hereCopy(here, app.selfId, app.now)}</span>
	</div>

	{#if bars}
		<div class="dwell" aria-label="Time here today">
			<span class="t-micro cap">Today</span>
			{#if bars.length}
				<ul class="bars" aria-label={dwellSummary(bars)}>
					{#each bars as b (b.userId)}
						<li>
							<span class="who t-label">{b.name}</span>
							<span class="track" aria-hidden="true">
								<span class="fill" style:width="{b.pct}%" style:background={colorOf(b.userId)}
								></span>
							</span>
							<span class="dur t-label tabular">{b.label}</span>
						</li>
					{/each}
				</ul>
			{:else}
				<span class="t-label none-yet">No visits yet today</span>
			{/if}
		</div>
	{/if}

	{#if confirming}
		<div class="confirm" role="alertdialog" aria-label="Confirm delete">
			<p>
				<strong>Delete {place.name}?</strong> Arrivals and departures there stop being announced. The
				history stays.
			</p>
			<div class="btns">
				<button type="button" class="ghost" onclick={() => (confirming = false)}>Cancel</button>
				<button
					type="button"
					class="danger"
					disabled={busy}
					data-testid="place-delete-confirm"
					onclick={remove}
				>
					Delete
				</button>
			</div>
		</div>
	{:else}
		<div class="actions">
			<button type="button" class="act" data-testid="place-edit" onclick={edit}>
				<Icon name="edit" size={16} /> Edit
			</button>
			<button
				type="button"
				class="act del"
				data-testid="place-delete"
				onclick={() => (confirming = true)}
			>
				<Icon name="trash" size={16} /> Delete
			</button>
		</div>
	{/if}
</article>

<style>
	.card {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		padding: 16px;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.head {
		display: flex;
		gap: 12px;
		align-items: center;
	}
	.badge {
		width: 44px;
		height: 44px;
		flex: none;
		border-radius: 14px;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		color: var(--accent-ink);
		border: 1px solid var(--accent-border);
	}
	.title {
		min-width: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 4px;
	}
	.name {
		max-width: 100%;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.aud {
		color: var(--text-secondary);
		font-weight: 600;
	}
	.pill {
		font-size: 12.5px;
		font-weight: 600;
		color: var(--text-secondary);
		background: var(--bg-surface-alt);
		border-radius: var(--radius-pill);
		padding: 2px 10px;
	}
	.here {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: 28px;
	}
	.stack {
		display: flex;
		flex: none;
	}
	.stack > :global(.avatar + .avatar) {
		margin-left: -6px;
	}
	.stack.none {
		width: 28px;
		height: 28px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--bg-surface-alt);
		color: var(--text-muted);
	}
	.copy {
		font-size: 14px;
		font-weight: 600;
		min-width: 0;
	}
	.here.empty .copy {
		color: var(--text-muted);
		font-weight: 500;
	}
	.dwell {
		background: var(--bg-surface-alt);
		border-radius: var(--radius-overlay);
		padding: 10px 12px;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.cap {
		color: var(--text-secondary);
	}
	.none-yet {
		color: var(--text-muted);
	}
	.bars {
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.bars li {
		display: grid;
		grid-template-columns: minmax(52px, 76px) 1fr 76px;
		align-items: center;
		gap: 10px;
	}
	.who {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.track {
		height: 8px;
		border-radius: 4px;
		background: var(--border-subtle);
		overflow: hidden;
	}
	.fill {
		display: block;
		height: 100%;
		border-radius: 4px;
		transform-origin: left;
		animation: grow var(--dur-slow) var(--ease-out) both;
	}
	@keyframes grow {
		from {
			transform: scaleX(0);
		}
	}
	.dur {
		color: var(--text-secondary);
		min-width: 52px;
		text-align: right;
	}
	.actions {
		display: flex;
		gap: 8px;
		border-top: 1px solid var(--border-subtle);
		padding-top: 10px;
		margin: 0 -4px -6px;
	}
	.act {
		flex: 1;
		min-height: 44px;
		border-radius: var(--radius-pill);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 6px;
		font-weight: 600;
		font-size: 14px;
		color: var(--accent-ink);
	}
	.act:active {
		background: var(--accent-tint);
	}
	.act.del {
		color: var(--err-text);
	}
	.act.del:active {
		background: var(--err-tint);
	}
	.confirm {
		background: var(--err-tint);
		border: 1px solid var(--err-border);
		border-radius: var(--radius-overlay);
		padding: 12px;
		display: flex;
		flex-direction: column;
		gap: 10px;
		font-size: 14px;
	}
	.btns {
		display: flex;
		gap: 8px;
		justify-content: flex-end;
	}
	.btns button {
		min-height: 44px;
		padding: 0 16px;
		border-radius: var(--radius-pill);
		font-weight: 600;
	}
	.btns .ghost {
		color: var(--text-secondary);
	}
	.btns .danger {
		background: var(--err);
		color: #fff;
	}
	.btns .danger:disabled {
		opacity: 0.6;
	}
	@media (prefers-reduced-motion: reduce) {
		.fill {
			animation: none;
		}
	}
</style>
