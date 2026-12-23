<script lang="ts">
	import { onMount } from 'svelte';
	import { app } from '../app/app.svelte';
	import { phones } from '../phones/phones.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import Switch from '../ui/Switch.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { PAUSE_BODY, PAUSE_TITLE, phoneHealth, sharingHint } from './logic';
	import './settings.css';

	let paused = $derived(app.sharingPaused);
	let confirming = $state(false);
	let busy = $state(false);

	const health = $derived(phoneHealth(phones.list, app.now));

	onMount(() => void phones.load());

	async function set(next: boolean) {
		busy = true;
		const ok = await app.setSharingPaused(next);
		busy = false;
		confirming = false;
		if (!ok) {
			toasts.show('Couldn’t change sharing — check your connection.');
			return;
		}
		paused = next;
		toasts.show(next ? 'Sharing paused' : 'Sharing resumed');
		void app.refreshMe();
	}

	function toggle(wantOn: boolean) {
		if (wantOn) void set(false);
		else confirming = true;
	}

	function toPhones() {
		document.getElementById('phones')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
	}
</script>

<h2 class="t-micro sg-head">My location sharing</h2>
<section class="sg" aria-label="My location sharing" data-testid="sharing-section">
	<div class="sr">
		<span class="sl">
			<Icon name={paused ? 'pause' : 'pin'} size={20} />
			<span class="stack">
				<span>Share my location</span>
				<span class="t-label sub" data-testid="sharing-hint">{sharingHint(paused)}</span>
			</span>
		</span>
		<Switch
			checked={!paused}
			label="Share my location"
			disabled={busy}
			onchange={toggle}
			data-testid="sharing-switch"
		/>
	</div>
	<button type="button" class="sr link" onclick={toPhones} data-testid="phone-health">
		<span class="sl">
			<Icon name="phone" size={20} />
			<span class="stack">
				<span>Phone health</span>
				<span class="t-label sub">{health.detail}</span>
			</span>
		</span>
		<span class="pill" data-tone={health.tone === 'none' ? 'warn' : health.tone}>
			{health.tone === 'ok' ? '✓ ' : ''}{health.title}
		</span>
	</button>
</section>

<Sheet
	open={confirming}
	title={PAUSE_TITLE}
	onclose={() => (confirming = false)}
	data-testid="pause-sheet"
>
	<p>{PAUSE_BODY}</p>
	{#snippet actions()}
		<Button onclick={() => set(true)} {busy} data-testid="pause-confirm">Pause sharing</Button>
		<Button variant="ghost" onclick={() => (confirming = false)}>Keep sharing</Button>
	{/snippet}
</Sheet>

<style>
	.pill {
		white-space: normal;
		text-align: right;
		max-width: 46%;
		flex: none;
	}
</style>
