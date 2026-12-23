<script lang="ts">
	import { app } from '../app/app.svelte';
	import { formatCountdown } from '../format/age';
	import { pingNotes } from '../ping/notes.svelte';
	import { askingNote, expiredNote, outcomeToast, pingView, PING_TTL_S } from '../ping/logic';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { firstName } from '../format/freshness';

	let {
		uid,
		name,
		paused = false,
		note = $bindable(''),
		onsent
	}: {
		uid: string;
		name: string;
		paused?: boolean;
		/** Status line for the card to show under the buttons ("Asking Alice…", "No answer yet …"). */
		note?: string;
		onsent?: () => void;
	} = $props();

	let tick = $state(Date.now());
	let busy = $state(false);

	const sentAt = $derived(app.pings[uid] ?? 0);
	const flashAt = $derived(app.pingFlash[uid] ?? 0);
	const nowS = $derived(Math.floor(tick / 1000 + app.fam.clockOffset));
	const view = $derived(pingView(sentAt, app.pingNoPush[uid] ?? false, nowS));
	const flashing = $derived(flashAt > 0 && nowS - flashAt < 3);

	$effect(() => {
		if (view.kind !== 'asking' && !flashing) return;
		const id = setInterval(() => (tick = Date.now()), 1000);
		return () => clearInterval(id);
	});

	$effect(() => {
		note =
			view.kind === 'asking'
				? askingNote(name, view.noPush)
				: view.kind === 'expired' && !flashing
					? expiredNote(name)
					: '';
		pingNotes[uid] = note;
		return () => {
			pingNotes[uid] = '';
		};
	});

	async function send() {
		if (busy || view.kind === 'asking' || paused) return;
		busy = true;
		const o = await app.ping(uid);
		busy = false;
		tick = Date.now();
		const msg = outcomeToast(o, name);
		if (o.kind === 'sent') onsent?.();
		// A "sent" outcome is already the note under the buttons; don't repeat it as a toast.
		if (msg && o.kind !== 'fresh' && o.kind !== 'sent') toasts.show(msg, { ms: 4200 });
	}
</script>

{#if flashing}
	<button type="button" class="btn ok" aria-live="polite">
		<Icon name="tick" size={18} stroke={2.6} /> Updated just now
	</button>
{:else if view.kind === 'asking'}
	<button
		type="button"
		class="btn tonal cooldown"
		aria-disabled="true"
		data-testid="ping-asking"
		style:--p={view.remaining / PING_TTL_S}
	>
		<span class="fill" aria-hidden="true"></span>
		<span class="ic"><Icon name="ping" size={18} /></span>
		<span class="tabular">Asking {firstName(name)}… · {formatCountdown(view.remaining)}</span>
	</button>
{:else}
	<button type="button" class="btn tonal" disabled={paused || busy} onclick={send}>
		<Icon name="ping" size={18} />
		{paused ? 'Sharing paused' : view.kind === 'expired' ? 'Ask again' : 'Ping'}
	</button>
{/if}

<style>
	.btn {
		position: relative;
		overflow: hidden;
		flex: 1;
		min-width: 0;
		min-height: 48px;
		padding: 0 16px;
		border-radius: var(--radius-pill);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		font: var(--type-body-strong);
		letter-spacing: var(--type-body-strong-tracking);
		border: 1px solid transparent;
		white-space: nowrap;
		transition:
			transform 120ms var(--ease-out),
			background-color var(--dur-fast) ease;
	}
	.btn:active:not(:disabled) {
		transform: scale(0.97);
	}
	.btn:disabled {
		opacity: 0.55;
	}
	.tonal {
		background: var(--accent-tint);
		color: var(--accent-ink);
		border-color: var(--accent-border);
	}
	.ok {
		background: var(--ok-tint);
		color: var(--ok-text);
		border-color: var(--ok-border);
	}
	.cooldown {
		font-size: 14px;
	}
	.fill {
		position: absolute;
		inset: 0;
		background: var(--accent);
		opacity: 0.14;
		transform-origin: left;
		transform: scaleX(var(--p));
		transition: transform 1s linear;
	}
	.ic {
		animation: ping-pulse 1.6s ease-in-out infinite;
		display: grid;
	}
	@keyframes ping-pulse {
		50% {
			opacity: 0.45;
		}
	}
	.cooldown > span:not(.fill) {
		position: relative;
	}
</style>
