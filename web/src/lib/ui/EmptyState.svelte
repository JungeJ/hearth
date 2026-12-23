<script lang="ts">
	import type { Snippet } from 'svelte';
	let { svg, title, children }: { svg: string; title: string; children?: Snippet } = $props();
</script>

<div class="empty">
	<!-- eslint-disable-next-line svelte/no-at-html-tags -- trusted, bundled illustration -->
	<div class="art" aria-hidden="true">{@html svg}</div>
	<h2 class="t-title">{title}</h2>
	{#if children}<p>{@render children()}</p>{/if}
</div>

<style>
	.empty {
		max-width: 320px;
		margin: 24px auto 0;
		padding: 24px;
		display: flex;
		flex-direction: column;
		align-items: center;
		text-align: center;
		gap: 10px;
	}
	.art {
		width: 240px;
		margin-bottom: 6px;
	}
	.art :global(svg) {
		width: 100%;
		height: auto;
	}
	p {
		color: var(--text-secondary);
	}
</style>
