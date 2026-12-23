<script lang="ts">
	import type { TimelineBlock } from '../api/types';
	import { blockTone } from '../app/day';

	let {
		blocks,
		start,
		end,
		now = null,
		cursor = null,
		ticks = true,
		height = 26
	}: {
		blocks: TimelineBlock[];
		start: number;
		end: number;
		now?: number | null;
		cursor?: number | null;
		ticks?: boolean;
		height?: number;
	} = $props();

	const span = $derived(Math.max(1, end - start));
	const pct = (t: number) => `${((Math.min(Math.max(t, start), end) - start) / span) * 100}%`;
	const w = (a: number, b: number) =>
		`${(Math.max(0, Math.min(b, end) - Math.max(a, start)) / span) * 100}%`;
	const nowIn = $derived(now != null && now > start && now < end);
</script>

<div class="tl" style:--h="{height}px">
	<div class="track" role="img" aria-label="Day timeline">
		{#if nowIn && now}
			<div class="future" style:left={pct(now)}></div>
		{/if}
		{#each blocks as b, i (i)}
			{@const tone = blockTone(b)}
			<div
				class="seg"
				data-tone={tone}
				style:left={pct(b.from)}
				style:width={w(b.from, b.to)}
				title={b.place?.name ?? 'Moving'}
			></div>
		{/each}
		{#if cursor != null}
			<div class="cursor" style:left={pct(cursor)}></div>
		{/if}
		{#if nowIn && now}
			<div class="now" style:left={pct(now)}></div>
		{/if}
	</div>
	{#if ticks}
		<div class="ticks t-micro" aria-hidden="true">
			<span>00</span><span>06</span><span>12</span><span>18</span><span>24</span>
		</div>
	{/if}
</div>

<style>
	.tl {
		width: 100%;
	}
	.track {
		position: relative;
		height: var(--h);
		border-radius: var(--radius-small);
		background: var(--bg-surface-alt);
		border: 1px solid var(--border-subtle);
		overflow: hidden;
	}
	.future {
		position: absolute;
		top: 0;
		bottom: 0;
		right: 0;
		background: repeating-linear-gradient(
			-45deg,
			transparent 0 5px,
			color-mix(in srgb, var(--border-strong) 45%, transparent) 5px 6px
		);
	}
	.seg {
		position: absolute;
		top: 3px;
		bottom: 3px;
		border-radius: 5px;
		min-width: 2px;
		--c: var(--tl-other);
		background: color-mix(in srgb, var(--c) 18%, transparent);
		box-shadow: inset 0 -3px 0 var(--c);
	}
	.seg[data-tone='home'] {
		--c: var(--tl-home);
	}
	.seg[data-tone='routine'] {
		--c: var(--tl-routine);
	}
	.seg[data-tone='transit'] {
		top: 50%;
		bottom: auto;
		height: 0;
		background: none;
		box-shadow: none;
		border-top: 2px dashed var(--tl-transit);
		border-radius: 0;
	}
	.now {
		position: absolute;
		top: 2px;
		bottom: 2px;
		width: 2px;
		margin-left: -1px;
		border-radius: 2px;
		background: var(--ok);
		box-shadow: 0 0 0 2px color-mix(in srgb, var(--ok) 25%, transparent);
	}
	.cursor {
		position: absolute;
		top: -1px;
		bottom: -1px;
		width: 3px;
		margin-left: -1.5px;
		border-radius: 2px;
		background: var(--accent);
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 25%, transparent);
	}
	.ticks {
		display: flex;
		justify-content: space-between;
		margin-top: 5px;
		color: var(--text-muted);
		font-size: 10px;
	}
</style>
