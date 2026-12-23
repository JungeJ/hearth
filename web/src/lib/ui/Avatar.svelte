<script lang="ts">
	import type { FreshState } from '../format/freshness';
	import { initials } from '../format/freshness';
	import { avatarInk } from '../format/ink';
	import Icon from './Icon.svelte';

	let {
		name,
		color,
		size = 44,
		photo = null,
		state = null,
		showDot = true
	}: {
		name: string;
		color: string;
		size?: number;
		photo?: string | null;
		state?: FreshState | null;
		showDot?: boolean;
	} = $props();

	const ink = $derived(avatarInk(color));
</script>

<span
	class="avatar"
	data-state={state}
	style:--size="{size}px"
	style:--av={ink.bg}
	style:color={photo ? undefined : ink.fg}
	style:background-image={photo ? `url("${photo}")` : undefined}
>
	{#if !photo}<span class="ini" aria-hidden="true" data-ini={initials(name)}></span>{/if}
	{#if showDot && state}
		<span class="dot" aria-hidden="true">
			{#if state === 'moving'}<Icon
					name="walk"
					size={7}
					stroke={0}
					fill
				/>{:else if state === 'paused'}<span class="bars"></span>{/if}
		</span>
	{/if}
</span>

<style>
	.avatar {
		position: relative;
		flex: none;
		width: var(--size);
		height: var(--size);
		border-radius: 50%;
		background: var(--av) center / cover;
		display: grid;
		place-items: center;
		color: #fff;
		font-weight: 700;
		font-size: calc(var(--size) * 0.36);
		letter-spacing: 0.2px;
		box-shadow: 0 0 0 2px var(--bg-surface);
	}
	/* Generated content: initials are decoration, not text that must match the accessible name. */
	.ini::before {
		content: attr(data-ini);
	}
	.avatar[data-state='paused'] {
		filter: grayscale(1);
	}
	.avatar[data-state='offline'] .ini {
		opacity: 0.55;
	}
	.avatar[data-state='offline'] {
		background-color: color-mix(in srgb, var(--av) 50%, var(--bg-surface-alt));
	}
	.dot {
		position: absolute;
		right: -2px;
		bottom: -2px;
		width: max(13px, calc(var(--size) * 0.3));
		height: max(13px, calc(var(--size) * 0.3));
		border-radius: 50%;
		border: 2px solid var(--bg-surface);
		background: var(--ok);
		display: grid;
		place-items: center;
		color: #fff;
		filter: none;
	}
	[data-state='stale'] .dot {
		background: var(--warn);
	}
	[data-state='offline'] .dot {
		background: var(--err);
	}
	[data-state='paused'] .dot {
		background: var(--paused);
	}
	[data-state='web'] .dot {
		background: var(--web);
	}
	.dot :global(svg) {
		transform: rotate(45deg);
	}
	.bars {
		width: 5px;
		height: 6px;
		border-left: 1.5px solid #fff;
		border-right: 1.5px solid #fff;
	}
</style>
