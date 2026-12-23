<script lang="ts">
	import { api, session } from '#lib/api/client.ts';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { AuthError, authErrorCopy, registerErrorCopy } from '#lib/api/auth.ts';
	import { previewInvite } from '#lib/family/family.ts';
	import {
		normalizeCode,
		passwordPill,
		registerInviteCode,
		registrationMode,
		validateRegister,
		type RegisterErrors
	} from '#lib/family/logic.ts';
	import Button from '#lib/ui/Button.svelte';
	import TextField from '#lib/ui/TextField.svelte';
	import { app } from '#lib/app/app.svelte.ts';
	import appIcon from '#lib/assets/illo/icon-app.svg';
	import Banner from '#lib/ui/Banner.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { ILLO } from '#lib/ui/illo.ts';

	// A join link sends people here with ?code=… (and ?mode=new for "Create account & join").
	const code = normalizeCode(page.url.searchParams.get('code') ?? '');
	let mode = $state<'signin' | 'new'>(
		page.url.searchParams.get('mode') === 'new' ? 'new' : 'signin'
	);
	let joining = $state<string | null>(null);
	let displayName = $state('');
	let touched = $state(false);
	let username = $state('');
	let password = $state('');
	let show = $state(false);
	let invite = $state(code);
	let regMode = $state<'open' | 'invite'>('open');
	let busy = $state(false);
	let error = $state<string | null>(null);
	/** The illustration makes way for the form at the first field and stays away: coming back when the
	 *  field loses focus would move the button from under the finger that is tapping it. */
	let compact = $state(false);
	const host = typeof location !== 'undefined' ? location.host : '';

	const errors = $derived<RegisterErrors>(
		touched ? validateRegister({ displayName, username, password }) : {}
	);
	const pw = $derived(passwordPill(password.length));

	onMount(() => {
		void api
			.GET('/config')
			.then(({ data }) => (regMode = registrationMode(data)))
			.catch(() => {});
		if (code.length === 8) {
			void previewInvite(code).then((s) => {
				if (s.kind === 'valid') joining = s.family;
			});
		}
	});

	async function register(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		touched = true;
		error = null;
		if (Object.keys(validateRegister({ displayName, username, password })).length) return;
		busy = true;
		try {
			const inviteCode = registerInviteCode(regMode, invite);
			await session.register(username, displayName, password, inviteCode);
			// The server joined us to the family already: don't send the link's code on to the join step.
			if (inviteCode) await goto(resolve('/login'), { replaceState: true });
			await app.afterLogin();
			// The layout moves us on: to the join step when a code came along, else the first-run screen.
		} catch (err) {
			error = registerErrorCopy(err instanceof AuthError ? err.kind : 'server', host);
		} finally {
			busy = false;
		}
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		error = null;
		busy = true;
		try {
			await session.login(username, password);
			await app.afterLogin();
			// The layout's auth effect moves us to the map once `app.authed` flips.
		} catch (err) {
			error = authErrorCopy(err instanceof AuthError ? err.kind : 'server', host);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Sign in · Hearth</title></svelte:head>

<main
	class="login"
	class:compact
	onfocusin={(e) => {
		if (e.target instanceof HTMLInputElement) compact = true;
	}}
>
	<div class="server t-label" title="This app talks only to the server it was opened from">
		<Icon name="server" size={14} />
		<span class="mono">{host}</span>
	</div>

	<header class="brand">
		<img src={appIcon} alt="" width="64" height="64" />
		<h1 class="t-display">Hearth</h1>
		<p>Your family, on your own map.<br />Private. Zero cloud. On your server.</p>
	</header>

	<!-- eslint-disable-next-line svelte/no-at-html-tags -- trusted, bundled illustration -->
	<div class="illo" aria-hidden="true">{@html ILLO.welcome}</div>

	<div class="seg" role="tablist" aria-label="Mode">
		<button
			type="button"
			role="tab"
			aria-selected={mode === 'signin'}
			class:on={mode === 'signin'}
			onclick={() => (mode = 'signin')}
		>
			Sign in
		</button>
		<button
			type="button"
			role="tab"
			aria-selected={mode === 'new'}
			class:on={mode === 'new'}
			onclick={() => (mode = 'new')}
		>
			New to Hearth
		</button>
		<span class="thumb" class:right={mode === 'new'}></span>
	</div>

	{#if mode === 'signin'}
		<form onsubmit={submit} novalidate>
			{#if joining}
				<Banner variant="ok" icon="home" title="Joining {joining}">
					Sign in to join this family.
				</Banner>
			{/if}
			{#if error}
				<Banner variant="err" icon="alert" title={error} />
			{/if}
			<label class="field">
				<span>Username</span>
				<input
					name="username"
					autocomplete="username"
					autocapitalize="none"
					autocorrect="off"
					spellcheck="false"
					enterkeyhint="next"
					bind:value={username}
				/>
			</label>
			<label class="field">
				<span>Password</span>
				<span class="pw">
					<input
						name="password"
						type={show ? 'text' : 'password'}
						autocomplete="current-password"
						enterkeyhint="go"
						bind:value={password}
					/>
					<button
						type="button"
						class="eye"
						aria-label={show ? 'Hide password' : 'Show password'}
						onclick={() => (show = !show)}
					>
						<Icon name={show ? 'eye-off' : 'eye'} size={20} />
					</button>
				</span>
			</label>
			<button type="submit" class="primary" disabled={busy}>
				{#if busy}<span class="dots" aria-label="Signing in"><i></i><i></i><i></i></span>{:else}Sign
					in to family map{/if}
			</button>
		</form>
	{:else}
		<form onsubmit={register} novalidate data-testid="register-form">
			{#if joining}
				<Banner variant="ok" icon="home" title="Joining {joining}">
					Create your personal account first.
				</Banner>
			{/if}
			{#if error}
				<Banner variant="err" icon="alert" title={error} />
			{/if}
			{#if regMode === 'invite'}
				<TextField
					label="Invite code"
					name="invite_code"
					bind:value={invite}
					hint="From a family member (Settings → Invite). Not needed if you’re the first person on this server."
					autocapitalize="characters"
					autocorrect="off"
					spellcheck="false"
					maxlength={16}
					enterkeyhint="next"
				/>
			{/if}
			<TextField
				label="Your name"
				name="display_name"
				bind:value={displayName}
				error={errors.displayName}
				autocomplete="given-name"
				maxlength={60}
				enterkeyhint="next"
				placeholder="Alice, Dad, Grandma…"
			/>
			<TextField
				label="Username"
				name="username"
				bind:value={username}
				error={errors.username}
				hint="Used to sign in on your family server."
				autocomplete="username"
				autocapitalize="none"
				autocorrect="off"
				spellcheck="false"
				maxlength={32}
				enterkeyhint="next"
			/>
			<TextField
				label="Password"
				name="password"
				secret
				bind:value={password}
				error={errors.password}
				autocomplete="new-password"
				enterkeyhint="go"
			>
				{#snippet pill()}
					<span class="pill tabular" class:ok={pw.ok}>{pw.text}</span>
				{/snippet}
			</TextField>
			<Button type="submit" {busy} busyLabel="Creating account" data-testid="register-submit">
				{code.length === 8 ? 'Create account & join family' : 'Create account'}
			</Button>
		</form>
	{/if}
</main>

<style>
	.login {
		position: fixed;
		inset: 0;
		overflow-y: auto;
		overscroll-behavior: contain;
		display: flex;
		flex-direction: column;
		align-items: stretch;
		gap: 16px;
		max-width: 480px;
		margin: 0 auto;
		padding: calc(env(safe-area-inset-top) + 16px) 24px calc(env(safe-area-inset-bottom) + 24px);
		background: var(--bg-canvas);
	}
	.server {
		align-self: flex-end;
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 32px;
		padding: 0 12px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		color: var(--text-secondary);
		max-width: 100%;
	}
	.server .mono {
		font-size: 12px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.brand {
		display: flex;
		flex-direction: column;
		align-items: center;
		text-align: center;
		gap: 6px;
		margin-top: 4px;
	}
	.brand img {
		border-radius: 16px;
		box-shadow: 0 10px 24px -8px rgba(232, 112, 58, 0.45);
		margin-bottom: 6px;
	}
	.brand p {
		color: var(--text-secondary);
	}
	.illo {
		max-height: 180px;
		overflow: hidden;
		display: flex;
		justify-content: center;
		transition:
			max-height var(--dur-base) var(--ease-out),
			opacity var(--dur-base) var(--ease-out);
	}
	.illo :global(svg) {
		width: 100%;
		max-width: 320px;
		height: auto;
	}
	.login.compact .illo {
		max-height: 0;
		opacity: 0;
	}
	.seg {
		position: relative;
		display: grid;
		grid-template-columns: 1fr 1fr;
		height: 44px;
		padding: 4px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		border: 1px solid var(--border-subtle);
	}
	.seg button {
		position: relative;
		z-index: 1;
		border-radius: var(--radius-pill);
		font-weight: 600;
		font-size: 14px;
		color: var(--text-secondary);
		transition: color var(--dur-fast);
	}
	.seg button.on {
		color: var(--text-primary);
	}
	.thumb {
		position: absolute;
		top: 4px;
		bottom: 4px;
		left: 4px;
		width: calc(50% - 4px);
		border-radius: var(--radius-pill);
		background: var(--bg-surface);
		box-shadow: 0 1px 3px rgba(0, 0, 0, 0.12);
		transition: transform var(--dur-base) var(--ease-out);
	}
	.thumb.right {
		transform: translateX(100%);
	}
	form {
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.field > span:first-child {
		font-size: 12.5px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	input {
		width: 100%;
		height: 52px;
		padding: 0 16px;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface-alt);
		font-size: 16px;
		color: var(--text-primary);
		outline: none;
		transition:
			border-color var(--dur-fast),
			background-color var(--dur-fast),
			box-shadow var(--dur-fast);
	}
	input:focus {
		border-color: var(--accent);
		background: var(--bg-surface);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.pw {
		position: relative;
		display: block;
	}
	.pw input {
		padding-right: 52px;
	}
	.eye {
		position: absolute;
		right: 2px;
		top: 2px;
		width: 48px;
		height: 48px;
		display: grid;
		place-items: center;
		color: var(--text-secondary);
	}
	.primary {
		margin-top: 4px;
		height: 52px;
		border-radius: var(--radius-pill);
		background: var(--accent);
		color: var(--text-on-accent);
		font: var(--type-body-strong);
		font-size: 16px;
		display: grid;
		place-items: center;
		box-shadow: 0 8px 20px -8px color-mix(in srgb, var(--accent) 70%, transparent);
		transition:
			transform 120ms var(--ease-out),
			background-color var(--dur-fast);
	}
	.primary:active:not(:disabled) {
		transform: scale(0.985);
		background: var(--accent-deep);
	}
	.primary:disabled {
		opacity: 0.85;
	}
	.dots {
		display: inline-flex;
		gap: 5px;
	}
	.dots i {
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: currentColor;
		animation: dot 900ms ease-in-out infinite;
	}
	.dots i:nth-child(2) {
		animation-delay: 150ms;
	}
	.dots i:nth-child(3) {
		animation-delay: 300ms;
	}
	@keyframes dot {
		50% {
			opacity: 0.3;
			transform: translateY(-2px);
		}
	}
	.pill {
		font-size: 11.5px;
		font-weight: 600;
		padding: 2px 8px;
		border-radius: var(--radius-pill);
		background: var(--bg-surface-alt);
		color: var(--text-secondary);
		transition:
			background-color var(--dur-fast),
			color var(--dur-fast);
	}
	.pill.ok {
		background: var(--ok-tint);
		color: var(--ok-text);
	}
</style>
