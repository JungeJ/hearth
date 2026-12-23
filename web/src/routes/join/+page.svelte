<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import { joinFamily, previewInvite } from '#lib/family/family.ts';
	import {
		CODE_LEN,
		expiryText,
		extractCode,
		joinErrorCopy,
		normalizeCode,
		type JoinState
	} from '#lib/family/logic.ts';
	import Banner from '#lib/ui/Banner.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';

	let code = $state(normalizeCode(page.url.searchParams.get('code') ?? ''));
	let jstate = $state<JoinState>({ kind: 'idle' });
	let seq = 0;

	const complete = $derived(code.length === CODE_LEN);
	const existing = $derived(app.me?.memberships?.[0]?.family ?? null);
	const preview = $derived(
		jstate.kind === 'valid' || jstate.kind === 'joining' || jstate.kind === 'already'
			? jstate
			: null
	);
	const failure = $derived(joinErrorCopy(jstate));
	const encoded = $derived(encodeURIComponent(code));

	// Auto-preview as soon as the 8th character is in.
	$effect(() => {
		const c = code;
		const n = ++seq;
		if (c.length !== CODE_LEN) {
			jstate = { kind: 'idle' };
			return;
		}
		jstate = { kind: 'checking' };
		void previewInvite(c).then((s) => {
			if (n === seq) jstate = s;
		});
	});

	function onInput(e: Event) {
		const el = e.currentTarget as HTMLInputElement;
		code = extractCode(el.value);
		el.value = code;
	}

	async function join() {
		if (jstate.kind !== 'valid') return;
		const { family, expiresAt } = jstate;
		jstate = { kind: 'joining', family, expiresAt };
		const next = await joinFamily(code, family);
		if (next.kind === 'joined') {
			await app.enterFamily();
			void goto(resolve('/'), { replaceState: true });
		} else jstate = next;
	}

	function back() {
		void goto(resolve(app.authed ? '/' : '/login'));
	}
</script>

<svelte:head><title>Join a family · Hearth</title></svelte:head>

<main class="join" data-testid="join" data-state={jstate.kind}>
	<button type="button" class="back" onclick={back}>
		<Icon name="back" size={20} /> Back
	</button>
	<h1 class="t-display">Join a family</h1>

	{#if existing}
		<Banner variant="ok" icon="check" title="You’re already a member of {existing.name}">
			Hearth supports one family per account for now.
		</Banner>
		<Button href={resolve('/')}>Open the map</Button>
	{:else}
		{#if jstate.kind === 'checking'}
			<section class="card muted" aria-busy="true" aria-label="Checking the invite">
				<div class="spin"></div>
				<p class="t-label">Checking the invite…</p>
			</section>
		{:else if preview}
			<section class="card invite">
				<p class="t-micro accent"><Icon name="home" size={14} /> Invited to family</p>
				<h2 class="fam" data-testid="preview-name">{preview.family}</h2>
				{#if jstate.kind === 'already'}
					<p class="t-label status">You’re already a member of {jstate.family}.</p>
				{:else}
					<p class="t-label status">
						<Icon name="tick" size={14} /> Valid invite · {jstate.kind === 'valid' ||
						jstate.kind === 'joining'
							? expiryText(jstate.expiresAt, app.serverNow())
							: ''}
					</p>
				{/if}

				{#if jstate.kind === 'already'}
					<Button href={resolve('/')} onclick={() => void app.enterFamily()}>Open the map</Button>
				{:else if app.authed}
					<Button
						busy={jstate.kind === 'joining'}
						busyLabel="Joining"
						onclick={join}
						data-testid="join-submit"
					>
						Join {preview.family}
					</Button>
				{:else}
					<Button
						href={`${resolve('/login')}?mode=new&code=${encoded}`}
						data-testid="join-create-account"
					>
						Create account &amp; join
					</Button>
					<Button
						variant="tonal"
						href={`${resolve('/login')}?code=${encoded}`}
						data-testid="join-signin"
					>
						I already have an account
					</Button>
				{/if}
			</section>
		{:else if failure}
			<section class="card bad" role="alert" data-testid="join-error">
				<Icon name="alert" size={20} />
				<p>{failure}</p>
			</section>
		{/if}

		<label class="field">
			<span class="lab">Enter {CODE_LEN}-character invite code</span>
			<span class="box">
				<input
					class="mono"
					value={code}
					oninput={onInput}
					maxlength={80}
					autocapitalize="characters"
					autocomplete="off"
					autocorrect="off"
					spellcheck="false"
					inputmode="text"
					enterkeyhint="go"
					placeholder="HRTH8K2M"
					aria-label="Invite code"
					data-testid="code-input"
				/>
				{#if code}
					<button type="button" class="clear" aria-label="Clear code" onclick={() => (code = '')}>
						<Icon name="close" size={18} />
					</button>
				{/if}
			</span>
			<span class="hint">
				Paste a full invite link and Hearth finds the code for you. {complete
					? ''
					: `${code.length}/${CODE_LEN}`}
			</span>
		</label>
	{/if}
</main>

<style>
	.join {
		max-width: 480px;
		margin: 0 auto;
		min-height: 100%;
		display: flex;
		flex-direction: column;
		gap: 16px;
		padding: calc(env(safe-area-inset-top) + 12px) 24px calc(env(safe-area-inset-bottom) + 24px);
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
	.card {
		display: flex;
		flex-direction: column;
		gap: 10px;
		padding: 20px 16px 16px;
		border-radius: var(--radius-card);
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		box-shadow: var(--shadow-floating);
		animation: rise var(--dur-base) var(--ease-out);
	}
	.card.invite {
		border-color: var(--accent-border);
	}
	.accent {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--accent-ink);
	}
	.fam {
		font: var(--type-display);
		font-size: 24px;
		letter-spacing: var(--type-display-tracking);
		overflow-wrap: anywhere;
	}
	.status {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--ok-text);
		margin-bottom: 6px;
	}
	.card.bad {
		flex-direction: row;
		align-items: flex-start;
		background: var(--err-tint);
		border-color: var(--err-border);
		color: var(--err-text);
		box-shadow: none;
	}
	.card.bad :global(svg) {
		flex: none;
		margin-top: 1px;
	}
	.card.muted {
		align-items: center;
		color: var(--text-secondary);
		box-shadow: none;
	}
	.spin {
		width: 28px;
		height: 28px;
		border-radius: 50%;
		border: 3px solid var(--border-subtle);
		border-top-color: var(--accent);
		animation: spin 1s linear infinite;
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.lab {
		font: var(--type-body-strong);
	}
	.box {
		position: relative;
		display: block;
	}
	input {
		width: 100%;
		height: 56px;
		padding: 0 52px 0 16px;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface-alt);
		font-size: 20px;
		letter-spacing: 3px;
		text-transform: uppercase;
		color: var(--text-primary);
		outline: none;
	}
	input::placeholder {
		color: var(--text-muted);
		opacity: 0.6;
	}
	input:focus {
		border-color: var(--accent);
		background: var(--bg-surface);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.clear {
		position: absolute;
		right: 4px;
		top: 4px;
		width: 48px;
		height: 48px;
		display: grid;
		place-items: center;
		color: var(--text-secondary);
	}
	.hint {
		font-size: 12.5px;
		color: var(--text-secondary);
	}
	@keyframes rise {
		from {
			opacity: 0;
			transform: translateY(8px);
		}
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
