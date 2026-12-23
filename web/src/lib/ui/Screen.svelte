<script lang="ts">
	import type { Snippet } from 'svelte';
	let { title, children }: { title: string; children: Snippet } = $props();
</script>

<div class="screen">
	<h1 class="t-display">{title}</h1>
	{@render children()}
</div>

<style>
	.screen {
		padding: calc(env(safe-area-inset-top) + 20px) max(16px, env(safe-area-inset-right)) 32px
			max(16px, env(safe-area-inset-left));
		display: flex;
		flex-direction: column;
		gap: 16px;
		max-width: 640px;
		margin: 0 auto;
	}
	h1 {
		padding: 0 4px;
	}
</style>
