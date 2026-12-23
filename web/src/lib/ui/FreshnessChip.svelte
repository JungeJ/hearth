<script lang="ts">
	import type { Freshness } from '../format/freshness';
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	let { f, compact = false }: { f: Freshness; compact?: boolean } = $props();
</script>

<span class="chip t-label" class:compact data-state={f.state} role="status">
	<Icon name={f.icon as IconName} size={14} stroke={2.2} fill={f.icon === 'walk'} />
	<span class="txt">{f.label}</span>
</span>

<style>
	.chip {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 26px;
		padding: 0 10px 0 8px;
		border-radius: var(--radius-pill);
		border: 1px solid transparent;
		white-space: nowrap;
		max-width: 100%;
		min-width: 0;
		background: var(--ok-tint);
		color: var(--ok-text);
		border-color: var(--ok-border);
	}
	.chip :global(svg) {
		flex: none;
		color: var(--ok);
	}
	.txt {
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.chip[data-state='stationary'] :global(svg) {
		color: var(--ok);
	}
	.chip[data-state='stale'] {
		background: var(--warn-tint);
		color: var(--warn-text);
		border-color: var(--warn-border);
	}
	.chip[data-state='stale'] :global(svg) {
		color: var(--warn);
	}
	.chip[data-state='offline'] {
		background: var(--err-tint);
		color: var(--err-text);
		border-color: var(--err-border);
	}
	.chip[data-state='offline'] :global(svg) {
		color: var(--err);
	}
	.chip[data-state='paused'] {
		background: var(--paused-tint);
		color: var(--paused-text);
		border-color: var(--border-strong);
	}
	.chip[data-state='paused'] :global(svg) {
		color: var(--paused);
	}
	.chip[data-state='web'] {
		background: var(--web-tint);
		color: var(--web-text);
		border-color: color-mix(in srgb, var(--web) 30%, transparent);
	}
	.chip[data-state='web'] :global(svg) {
		color: var(--web);
	}
	.compact {
		height: 22px;
		padding: 0 8px 0 6px;
	}
</style>
