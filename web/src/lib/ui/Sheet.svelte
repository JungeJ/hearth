<script lang="ts">
	import type { Snippet } from 'svelte';
	import { fade, fly } from 'svelte/transition';
	import { theme } from '../app/theme.svelte';

	let {
		open,
		title,
		onclose,
		children,
		actions,
		...rest
	}: {
		open: boolean;
		title: string;
		onclose: () => void;
		children: Snippet;
		actions: Snippet;
		[k: string]: unknown;
	} = $props();
	const d = $derived(theme.reducedMotion ? 0 : 240);
	const uid = $props.id();
	/** Render at <body> level so the sheet covers the tab bar (screens live in a stacking context). */
	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return { destroy: () => node.remove() };
	}
	function onkey(e: KeyboardEvent) {
		if (open && e.key === 'Escape') onclose();
	}
</script>

<svelte:window onkeydown={onkey} />

{#if open}
	<div class="portal" use:portal>
		<div
			class="scrim"
			role="presentation"
			onclick={onclose}
			transition:fade|global={{ duration: d }}
		></div>
		<div
			class="sheet"
			role="dialog"
			aria-modal="true"
			aria-labelledby="{uid}-t"
			transition:fly|global={{ y: 400, duration: d, opacity: 1 }}
			{...rest}
		>
			<span class="handle" aria-hidden="true"></span>
			<h2 id="{uid}-t" class="t-headline">{title}</h2>
			<div class="body">{@render children()}</div>
			<div class="actions">{@render actions()}</div>
		</div>
	</div>
{/if}

<style>
	.scrim {
		position: fixed;
		inset: 0;
		z-index: 90;
		background: var(--scrim);
		-webkit-backdrop-filter: blur(2px);
		backdrop-filter: blur(2px);
	}
	.sheet {
		position: fixed;
		left: 0;
		right: 0;
		bottom: 0;
		z-index: 91;
		max-width: 560px;
		margin: 0 auto;
		max-height: 90dvh;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		gap: 14px;
		padding: 10px 20px calc(env(safe-area-inset-bottom) + 16px);
		background: var(--bg-surface);
		border-radius: var(--radius-sheet) var(--radius-sheet) 0 0;
		box-shadow: var(--shadow-sheet);
	}
	.handle {
		align-self: center;
		width: 36px;
		height: 4px;
		border-radius: 2px;
		background: var(--border-strong);
	}
	.body {
		color: var(--text-secondary);
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.actions {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
</style>
