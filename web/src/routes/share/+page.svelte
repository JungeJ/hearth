<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.ts';
	import { app } from '#lib/app/app.svelte.ts';
	import {
		GEO_TIMEOUT_MS,
		canRetry,
		geoProblem,
		shareBody,
		shareTitle,
		webFixBody,
		type ShareProblem,
		type ShareStep
	} from '#lib/ping/logic.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';

	// The screen a ping notification opens: one high-accuracy browser fix, posted as
	// this member's own location, then "Shared ✓" and the map. No extra Send button.
	const pingId = $derived(page.url.searchParams.get('ping') ?? '');
	let step = $state<ShareStep>({ kind: 'loading' });
	let name = '';
	let ran = false;

	function fail(reason: ShareProblem) {
		step = { kind: 'problem', reason, name };
	}

	function fix(): Promise<GeolocationPosition> {
		return new Promise((ok, err) =>
			navigator.geolocation.getCurrentPosition(ok, err, {
				enableHighAccuracy: true,
				timeout: GEO_TIMEOUT_MS,
				maximumAge: 0
			})
		);
	}

	async function run() {
		step = { kind: 'loading' };
		if (!/^\d+$/.test(pingId)) return fail('not-found');
		let info;
		try {
			const { data, response } = await api.GET('/me/pings/{id}', {
				params: { path: { id: Number(pingId) } }
			});
			if (response.status === 404 || !data) return fail('not-found');
			info = data;
		} catch {
			return fail('network');
		}
		name = info.requested_by.display_name;
		if (info.status === 'fulfilled') {
			step = { kind: 'done', name, already: true };
			return leave();
		}
		if (info.status === 'expired') return fail('expired');
		if (app.sharingPaused) return fail('paused');
		if (!('geolocation' in navigator)) return fail('unsupported');

		step = { kind: 'locating', name };
		let pos: GeolocationPosition;
		try {
			pos = await fix();
		} catch (e) {
			return fail(geoProblem((e as GeolocationPositionError)?.code));
		}
		step = { kind: 'sending', name };
		try {
			const { response } = await api.POST('/locations', {
				body: webFixBody(pos.coords, app.serverNow(), pingId)
			});
			if (!response.ok) return fail('network');
		} catch {
			return fail('network');
		}
		step = { kind: 'done', name, already: false };
		leave();
	}

	function leave() {
		setTimeout(() => {
			if (page.url.pathname.endsWith('/share')) goto(resolve('/')).catch(() => {});
		}, 2400);
	}

	onMount(() => {
		if (ran) return;
		ran = true;
		void run();
	});

	const problem = $derived(step.kind === 'problem' ? step : null);
</script>

<main class="share" data-testid="share-screen" data-step={step.kind}>
	<div class="card" role="status" aria-live="polite">
		<div class="badge" class:ok={step.kind === 'done'} class:bad={step.kind === 'problem'}>
			{#if step.kind === 'done'}
				<Icon name="tick" size={36} stroke={2.6} />
			{:else if step.kind === 'problem'}
				<Icon name="alert" size={34} />
			{:else}
				<span class="ring" aria-hidden="true"></span>
				<Icon name="pin" size={30} />
			{/if}
		</div>
		<h1 class="t-headline" data-testid="share-title">{shareTitle(step)}</h1>
		{#if shareBody(step)}<p data-testid="share-body">{shareBody(step)}</p>{/if}
		{#if problem}
			<div class="act">
				{#if canRetry(problem.reason)}
					<Button onclick={() => void run()} data-testid="share-retry">Try again</Button>
				{/if}
				<Button variant="ghost" onclick={() => goto(resolve('/'))}>Open the map</Button>
			</div>
		{/if}
	</div>
</main>

<style>
	.share {
		min-height: 100%;
		display: grid;
		place-items: center;
		padding: calc(env(safe-area-inset-top) + 24px) 24px 24px;
	}
	.card {
		width: 100%;
		max-width: 360px;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 12px;
		text-align: center;
	}
	h1 {
		margin: 8px 0 0;
	}
	p {
		margin: 0;
		color: var(--text-secondary);
	}
	.badge {
		position: relative;
		width: 88px;
		height: 88px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		color: var(--accent-ink);
		border: 1px solid var(--accent-border);
	}
	.badge.ok {
		background: var(--ok-tint);
		color: var(--ok-text);
		border-color: var(--ok-border);
		animation: pop 320ms var(--ease-out);
	}
	.badge.bad {
		background: var(--err-tint, var(--bg-surface-alt));
		color: var(--err-text, var(--text-primary));
		border-color: var(--err-border);
	}
	.ring {
		position: absolute;
		inset: -1px;
		border-radius: 50%;
		border: 2px solid var(--accent);
		opacity: 0.5;
		animation: pulse 1.6s ease-out infinite;
	}
	.act {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin-top: 12px;
	}
	@keyframes pulse {
		from {
			transform: scale(0.85);
			opacity: 0.6;
		}
		to {
			transform: scale(1.35);
			opacity: 0;
		}
	}
	@keyframes pop {
		from {
			transform: scale(0.7);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.ring,
		.badge.ok {
			animation: none;
		}
	}
</style>
