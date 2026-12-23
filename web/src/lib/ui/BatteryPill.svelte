<script lang="ts">
	import type { BatteryInfo } from '../format/freshness';
	import Icon from './Icon.svelte';

	let { b }: { b: BatteryInfo } = $props();
	const level = $derived(b.kind === 'unknown' ? 0 : Math.max(1, b.bars));
</script>

<span class="pill t-label" data-kind={b.kind} aria-label={b.aria} role="img">
	<svg class="batt" width="20" height="12" viewBox="0 0 20 12" aria-hidden="true">
		<rect
			x="0.75"
			y="0.75"
			width="16"
			height="10.5"
			rx="2.6"
			fill="none"
			stroke="currentColor"
			stroke-width="1.5"
		/>
		<rect x="18" y="4" width="1.6" height="4" rx="0.8" fill="currentColor" />
		{#if b.kind !== 'unknown'}
			<rect
				class="lvl"
				x="2.5"
				y="2.5"
				width={Math.max(1.6, (12.5 * level) / 4)}
				height="7"
				rx="1.2"
			/>
		{/if}
	</svg>
	<span>{b.label}</span>
	{#if b.kind === 'charging'}<Icon name="bolt" size={12} stroke={0} fill />{/if}
</span>

<style>
	.pill {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		height: 26px;
		padding: 0 9px 0 8px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		border: 1px solid var(--border-subtle);
		color: var(--text-primary);
		font-weight: 600;
		white-space: nowrap;
		flex: none;
	}
	.batt {
		color: var(--text-secondary);
	}
	.lvl {
		fill: var(--text-primary);
	}
	[data-kind='charging'] {
		background: var(--ok-tint);
		border-color: var(--ok-border);
		color: var(--ok-text);
	}
	[data-kind='charging'] .batt,
	[data-kind='charging'] :global(svg) {
		color: var(--ok);
	}
	[data-kind='charging'] .lvl {
		fill: var(--ok);
	}
	[data-kind='low'] {
		background: var(--err-tint);
		border-color: var(--err-border);
		color: var(--err-text);
		font-weight: 700;
	}
	[data-kind='low'] .batt {
		color: var(--err);
	}
	[data-kind='low'] .lvl {
		fill: var(--err);
	}
	[data-kind='unknown'] {
		color: var(--text-muted);
	}
</style>
