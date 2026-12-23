<script lang="ts">
	import type { ConnState } from '../app/app.svelte';
	import Icon from '../ui/Icon.svelte';

	let {
		name,
		count,
		conn,
		oninvite
	}: { name: string | null; count: number; conn: ConnState; oninvite: () => void } = $props();

	const connLabel = $derived(
		conn === 'live' ? 'Live' : conn === 'unreachable' ? 'Offline' : 'Connecting'
	);
</script>

<div class="pill glass">
	<span class="dot" data-conn={conn} role="img" aria-label="Connection: {connLabel}"></span>
	{#if name}
		<span class="name">{name}</span>
		<span class="count tabular">· {count} {count === 1 ? 'member' : 'members'}</span>
	{:else}
		<span class="skeleton" style="width:140px;height:16px"></span>
	{/if}
	<button type="button" class="invite" onclick={oninvite}>
		<Icon name="plus" size={15} stroke={2.6} /> Invite
	</button>
</div>

<style>
	.pill {
		display: flex;
		align-items: center;
		gap: 8px;
		height: 48px;
		padding: 0 6px 0 16px;
		border-radius: var(--radius-pill);
	}
	.dot {
		flex: none;
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--ok);
		box-shadow: 0 0 0 3px var(--ok-tint);
		transition: background-color var(--dur-base);
	}
	.dot[data-conn='connecting'],
	.dot[data-conn='idle'] {
		background: var(--warn);
		box-shadow: 0 0 0 3px var(--warn-tint);
		animation: conn-pulse 1.4s ease-in-out infinite;
	}
	.dot[data-conn='unreachable'] {
		background: var(--err);
		box-shadow: 0 0 0 3px var(--err-tint);
	}
	@keyframes conn-pulse {
		50% {
			opacity: 0.4;
		}
	}
	.name {
		font: var(--type-body-strong);
		font-weight: 700;
		letter-spacing: -0.2px;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		min-width: 0;
	}
	.count {
		flex: none;
		font-size: 12px;
		color: var(--text-secondary);
		margin-right: auto;
		white-space: nowrap;
	}
	.invite {
		flex: none;
		margin-left: auto;
		display: inline-flex;
		align-items: center;
		gap: 4px;
		height: 36px;
		padding: 0 14px 0 11px;
		border-radius: var(--radius-pill);
		background: var(--accent-tint);
		color: var(--accent-ink);
		font-weight: 700;
		font-size: 13.5px;
	}
	.invite:active {
		transform: scale(0.96);
	}
</style>
