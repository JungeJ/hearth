<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { app } from '../app/app.svelte';
	import QrCode from '../phones/QrCode.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { createInvite, type Invite } from './family';
	import { expiryText, formatCode, inviteMessage, joinLink } from './logic';

	let { familyId, familyName }: { familyId: string; familyName: string } = $props();

	let invite = $state<Invite | null>(null);
	let failed = $state(false);
	let busy = $state(false);

	const link = $derived(
		invite ? joinLink(location.origin, resolve('/').replace(/\/$/, ''), invite.code) : ''
	);

	async function make() {
		busy = true;
		failed = false;
		const res = await createInvite(familyId);
		busy = false;
		if (res) invite = res;
		else failed = true;
	}

	onMount(() => void make());

	async function copy(text: string, what: string) {
		try {
			await navigator.clipboard.writeText(text);
			toasts.show(`${what} copied`);
		} catch {
			toasts.show('Could not copy — select the text and copy it by hand');
		}
	}

	async function share() {
		if (!invite) return;
		const text = inviteMessage(familyName, link);
		if (typeof navigator.share === 'function') {
			try {
				await navigator.share({ title: `Join ${familyName} on Hearth`, text });
				return;
			} catch (e) {
				if (e instanceof DOMException && e.name === 'AbortError') return;
			}
		}
		await copy(link, 'Invite link');
	}
</script>

<section class="card" data-testid="invite-card">
	{#if invite}
		<div class="qr"><QrCode text={link} label="QR code for the invite link to {familyName}" /></div>
		<p class="t-micro cap">Invite code</p>
		<button
			type="button"
			class="code mono"
			data-testid="invite-code"
			aria-label="Invite code {formatCode(invite.code)}. Tap to copy."
			onclick={() => copy(invite!.code, 'Code')}
		>
			{formatCode(invite.code)}
		</button>
		<p class="t-label meta">
			<Icon name="clock" size={14} />
			{expiryText(invite.expiresAt, app.serverNow())} · works once
		</p>
		<div class="actions">
			<Button onclick={share} data-testid="invite-share">
				<Icon name="share" size={20} /> Share invite link
			</Button>
			<Button variant="tonal" onclick={() => copy(link, 'Invite link')}>
				<Icon name="copy" size={20} /> Copy link
			</Button>
		</div>
		<p class="t-label fine">
			Scan the QR code with their phone camera, or send the link. A new invite replaces this one.
		</p>
		<Button variant="ghost" {busy} busyLabel="Creating invite" onclick={make}>
			Create a new code
		</Button>
	{:else if failed}
		<p class="fail" role="alert">Couldn’t create an invite. Check your connection and try again.</p>
		<Button {busy} busyLabel="Creating invite" onclick={make}>Try again</Button>
	{:else}
		<div class="spin" role="status" aria-label="Creating invite"></div>
	{/if}
</section>

<style>
	.card {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		padding: 20px 16px 12px;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 10px;
		text-align: center;
	}
	.qr {
		width: 100%;
		display: grid;
		place-items: center;
	}
	.cap {
		color: var(--text-secondary);
		margin-top: 4px;
	}
	.code {
		font-size: 30px;
		font-weight: 700;
		letter-spacing: 4px;
		color: var(--text-primary);
		padding: 4px 12px;
		border-radius: var(--radius-overlay);
		min-height: 44px;
	}
	.code:active {
		background: var(--bg-surface-alt);
	}
	.meta {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--ok-text);
	}
	.actions {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin-top: 6px;
	}
	.fine {
		color: var(--text-secondary);
		max-width: 300px;
	}
	.fail {
		color: var(--err-text);
	}
	.spin {
		width: 32px;
		height: 32px;
		margin: 24px 0;
		border-radius: 50%;
		border: 3px solid var(--border-subtle);
		border-top-color: var(--accent);
		animation: spin 1s linear infinite;
	}
	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.spin {
			animation: none;
		}
	}
</style>
