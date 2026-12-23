<script lang="ts">
	import { app } from '../app/app.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import TextField from '../ui/TextField.svelte';
	import { DELETE_WORD, canDeleteAccount, deleteErrorCopy } from './logic';
	import { deleteAccount } from './settings';
	import './settings.css';

	let open = $state(false);
	let typed = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state<string | null>(null);

	function close() {
		open = false;
		typed = '';
		password = '';
		error = null;
	}

	async function doDelete() {
		if (!canDeleteAccount(typed, password)) return;
		busy = true;
		error = null;
		const r = await deleteAccount(password);
		busy = false;
		if (!r.ok) {
			error = deleteErrorCopy(r.status);
			return;
		}
		open = false;
		await app.accountDeleted();
	}
</script>

<h2 class="t-micro sg-head">Danger zone</h2>
<section class="sg danger-zone" aria-label="Danger zone" data-testid="danger-zone">
	<button type="button" class="sr link danger" onclick={() => app.logout()} data-testid="sign-out">
		<span class="sl"><Icon name="logout" size={20} /> Sign out</span>
	</button>
	<button
		type="button"
		class="sr link danger"
		onclick={() => (open = true)}
		data-testid="delete-account"
	>
		<span class="sl"><Icon name="trash" size={20} /> Delete my account</span>
	</button>
</section>

<Sheet {open} title="Delete your account?" onclose={close} data-testid="delete-sheet">
	<p>
		This permanently deletes your account, your location history, your photo and your phone
		connections, and removes you from your family. It cannot be undone.
	</p>
	<TextField
		label="Type {DELETE_WORD} to confirm"
		bind:value={typed}
		autocomplete="off"
		autocapitalize="characters"
		data-testid="delete-word"
	/>
	<TextField
		label="Your password"
		secret
		bind:value={password}
		autocomplete="current-password"
		{error}
		data-testid="delete-password"
	/>
	{#snippet actions()}
		<Button
			variant="danger"
			{busy}
			disabled={!canDeleteAccount(typed, password)}
			onclick={doDelete}
			data-testid="delete-confirm"
		>
			Delete my account
		</Button>
		<Button variant="ghost" onclick={close}>Cancel</Button>
	{/snippet}
</Sheet>

<style>
	.danger,
	.danger :global(svg) {
		color: var(--err-text);
	}
</style>
