<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { app } from '../app/app.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import { ILLO } from '../ui/illo';
	import { createFamily } from './family';
	import InviteCard from './InviteCard.svelte';
	import { nameSuggestions, validateFamilyName } from './logic';
	import TextField from '../ui/TextField.svelte';
	import type { Family } from '../api/types';

	type Step = 'choose' | 'name' | 'invite';
	let step = $state<Step>('choose');
	let name = $state('');
	let touched = $state(false);
	let busy = $state(false);
	let failed = $state(false);
	let created = $state<Family | null>(null);

	const me = $derived(app.me?.user ?? null);
	const nameError = $derived(touched ? validateFamilyName(name) : null);

	async function create(e: SubmitEvent) {
		e.preventDefault();
		touched = true;
		if (busy || validateFamilyName(name)) return;
		busy = true;
		failed = false;
		const f = await createFamily(name);
		busy = false;
		if (f) {
			created = f;
			step = 'invite';
		} else failed = true;
	}

	async function openMap() {
		busy = true;
		await app.enterFamily();
		busy = false;
	}
</script>

<main class="first" data-testid="first-run" data-step={step}>
	{#if step === 'choose'}
		<header class="hero">
			<!-- eslint-disable-next-line svelte/no-at-html-tags -- trusted, bundled illustration -->
			<div class="illo" aria-hidden="true">{@html ILLO.welcome}</div>
			<h1 class="t-display">Welcome{me ? `, ${me.display_name}` : ''}</h1>
			<p class="sub">
				You’re not in a family yet. Start one for the people you love, or join one you’ve been
				invited to.
			</p>
		</header>
		<div class="actions">
			<Button onclick={() => (step = 'name')} data-testid="create-family">
				<Icon name="family" size={20} /> Create a family
			</Button>
			<Button
				variant="tonal"
				href={resolve('/join')}
				onclick={(e: MouseEvent) => {
					e.preventDefault();
					void goto(resolve('/join'));
				}}
				data-testid="join-code"
			>
				<Icon name="user-plus" size={20} /> Join with a code
			</Button>
			<Button variant="ghost" onclick={() => app.logout()}>Sign out</Button>
		</div>
	{:else if step === 'name'}
		<button type="button" class="back" onclick={() => (step = 'choose')}>
			<Icon name="back" size={20} /> Back
		</button>
		<header>
			<p class="t-micro step">Step 1 of 2</p>
			<h1 class="t-headline">Name your family circle</h1>
			<p class="sub">Everyone you invite will see this name at the top of their map.</p>
		</header>
		<form onsubmit={create} novalidate>
			<TextField
				label="Family name"
				bind:value={name}
				error={nameError}
				maxlength={60}
				autocomplete="off"
				enterkeyhint="go"
				placeholder="The Millers"
				data-testid="family-name"
			/>
			<div class="chips" aria-label="Suggestions">
				{#each nameSuggestions(me?.display_name ?? '') as s (s)}
					<button type="button" class="chip" onclick={() => (name = s)}>{s}</button>
				{/each}
			</div>
			{#if failed}
				<p class="fail" role="alert">
					Couldn’t create the family. Check your connection and try again.
				</p>
			{/if}
			<Button type="submit" {busy} busyLabel="Creating family" data-testid="create-family-submit">
				Create family
			</Button>
		</form>
	{:else if created}
		<header>
			<p class="t-micro step">Step 2 of 2</p>
			<h1 class="t-headline">Invite your family</h1>
			<p class="sub">
				<strong>{created.name}</strong> is ready — you’re the only one in it so far. Share this code so
				they can join.
			</p>
		</header>
		<InviteCard familyId={created.id} familyName={created.name} />
		<Button {busy} busyLabel="Opening the map" onclick={openMap} data-testid="open-map">
			Open the map
		</Button>
		<p class="t-label fine">You can invite people any time from Settings → Family.</p>
	{/if}
</main>

<style>
	.first {
		max-width: 480px;
		margin: 0 auto;
		min-height: 100%;
		display: flex;
		flex-direction: column;
		gap: 16px;
		padding: calc(env(safe-area-inset-top) + 24px) 24px calc(env(safe-area-inset-bottom) + 24px);
	}
	.hero {
		display: flex;
		flex-direction: column;
		align-items: center;
		text-align: center;
		gap: 10px;
		margin-top: 8px;
	}
	.illo {
		width: 100%;
		display: flex;
		justify-content: center;
		margin-bottom: 8px;
	}
	.illo :global(svg) {
		width: 100%;
		max-width: 320px;
		height: auto;
	}
	.sub {
		color: var(--text-secondary);
	}
	.step {
		color: var(--accent-ink);
		margin-bottom: 4px;
	}
	header {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.actions,
	form {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.back {
		align-self: flex-start;
		display: inline-flex;
		align-items: center;
		gap: 2px;
		min-height: 44px;
		margin-left: -8px;
		padding: 0 8px;
		color: var(--text-secondary);
		font-weight: 600;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.chip {
		min-height: 36px;
		padding: 0 14px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		font-size: 14px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	.chip:active {
		background: var(--bg-surface-alt);
	}
	.fail {
		color: var(--err-text);
	}
	.fine {
		color: var(--text-secondary);
		text-align: center;
	}
</style>
