<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { app } from '../app/app.svelte';
	import EmptyState from '../ui/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import { ILLO } from '../ui/illo';

	const name = $derived((app.farewell ?? '').split(' ')[0]);

	function done() {
		app.farewell = null;
		goto(resolve('/login'), { replaceState: true }).catch(() => {});
	}
</script>

<main class="bye" data-testid="goodbye">
	<EmptyState svg={ILLO.welcome} title={name ? `Goodbye, ${name}` : 'Goodbye'}>
		Your account and everything you shared — locations, photo and phone connections — were deleted
		from the server. You can remove OwnTracks from your phone now.
	</EmptyState>
	<div class="act"><Button onclick={done} data-testid="goodbye-done">Back to sign in</Button></div>
</main>

<style>
	.bye {
		position: fixed;
		inset: 0;
		overflow-y: auto;
		background: var(--bg-canvas);
		padding: calc(env(safe-area-inset-top) + 48px) 24px 32px;
		display: flex;
		flex-direction: column;
		align-items: center;
	}
	.act {
		width: 100%;
		max-width: 320px;
		margin-top: 12px;
		display: flex;
		flex-direction: column;
	}
</style>
