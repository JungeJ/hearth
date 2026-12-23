<script lang="ts">
	import { onDestroy } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import {
		POLL_MS,
		defaultLabel,
		installLinks,
		isOwnTracksLink,
		manualFields,
		manualToggles,
		nextStep,
		platformName,
		prevStep,
		progressLabel,
		replacedBy,
		stepTitle,
		type DeviceTokenCreated,
		type Platform,
		type Step
	} from '#lib/phones/logic.ts';
	import { phones } from '#lib/phones/phones.svelte.ts';
	import QrCode from '#lib/phones/QrCode.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Screen from '#lib/ui/Screen.svelte';
	import { toasts } from '#lib/ui/toast.svelte.ts';

	let step = $state<Step>('platform');
	let platform = $state<Platform | null>(null);
	let label = $state('');
	let labelTouched = $state(false);
	let created = $state<DeviceTokenCreated | null>(null);
	let creating = $state(false);
	let createError = $state(false);
	let revoked = $state(false);
	let showSecret = $state(false);
	let stopWatch: (() => void) | null = null;

	const displayName = $derived(app.me?.user.display_name ?? '');
	const replaced = $derived(platform ? replacedBy(phones.list, platform) : null);
	const links = $derived(platform ? installLinks(platform) : []);
	const back = $derived(prevStep(step));
	const fields = $derived(created ? manualFields(created) : []);
	const toggles = $derived(created ? manualToggles(created) : []);
	const canOpen = $derived(!!created && isOwnTracksLink(created.config_url));
	// Leaving mid-setup would lose the one-time token.
	const guarded = $derived(step === 'setup' || step === 'waiting');

	$effect(() => {
		void phones.load();
	});

	function choose(p: Platform) {
		platform = p;
		if (!labelTouched) label = defaultLabel(p, displayName);
	}

	async function create() {
		if (!platform || creating) return;
		creating = true;
		createError = false;
		const res = await phones.create(platform, label.trim() || defaultLabel(platform, displayName));
		creating = false;
		if (!res) {
			createError = true;
			return;
		}
		created = res;
		step = nextStep('install');
	}

	function startWaiting() {
		if (!created) return;
		step = 'waiting';
		revoked = false;
		stopWatch?.();
		stopWatch = phones.watch(
			created.device_token.id,
			{
				onFirst: () => {
					stopWatch = null;
					step = 'done';
				},
				onRevoked: () => {
					stopWatch = null;
					revoked = true;
				}
			},
			POLL_MS
		);
	}

	function restart() {
		stopWatch?.();
		stopWatch = null;
		created = null;
		revoked = false;
		showSecret = false;
		createError = false;
		step = 'platform';
	}

	async function copy(text: string, what: string) {
		try {
			await navigator.clipboard.writeText(text);
			toasts.show(`${what} copied`);
		} catch {
			toasts.show('Could not copy — select the text and copy it by hand');
		}
	}

	function showMe() {
		phones.selectSelf();
		void goto(resolve('/'));
	}

	onDestroy(() => stopWatch?.());

	beforeNavigate((nav) => {
		if (!guarded || !created) return;
		if (!confirm('Leave setup? The phone password is shown only once and will be lost.')) {
			nav.cancel();
		}
	});
</script>

<svelte:head><title>Connect a phone · Hearth</title></svelte:head>
<svelte:window
	onbeforeunload={(e: BeforeUnloadEvent) => {
		if (guarded && created) e.preventDefault();
	}}
/>

<Screen title="Connect a phone">
	<p class="t-micro progress" data-testid="progress">{progressLabel(step)}</p>
	<h2 class="t-title" data-testid="step-title">{stepTitle(step, platform)}</h2>

	{#if step === 'platform'}
		<section class="card">
			<div class="plats" role="radiogroup" aria-label="Phone type">
				{#each ['ios', 'android'] as const as p (p)}
					<button
						type="button"
						role="radio"
						aria-checked={platform === p}
						class="plat"
						class:on={platform === p}
						onclick={() => choose(p)}
					>
						<Icon name="phone" size={22} />
						{platformName(p)}
					</button>
				{/each}
			</div>
			{#if platform}
				<label class="field">
					<span>Name this phone</span>
					<input
						type="text"
						maxlength="60"
						bind:value={label}
						oninput={() => (labelTouched = true)}
						autocomplete="off"
					/>
				</label>
				{#if replaced}
					<p class="note warn" role="status">
						<Icon name="alert" size={18} />
						<span>
							This will replace <strong>{replaced.label || platformName(platform)}</strong>, which
							will stop sharing.
						</span>
					</p>
				{/if}
			{/if}
		</section>
		<div class="actions">
			<button type="button" class="primary" disabled={!platform} onclick={() => (step = 'install')}>
				Continue
			</button>
			<a class="ghost" href={resolve('/settings')}>Cancel</a>
		</div>
	{:else if step === 'install' && platform}
		<section class="card">
			<p>
				Hearth reads your location from the free <strong>OwnTracks</strong> app. Install it, open it once,
				then come back here.
			</p>
			<!-- eslint-disable svelte/no-navigation-without-resolve -- external store links -->
			<div class="links">
				{#each links as l (l.href)}
					<a
						class={l.primary ? 'primary' : 'secondary'}
						href={l.href}
						target="_blank"
						rel="noopener noreferrer"
					>
						{l.label}
						<Icon name="external" size={18} />
					</a>
				{/each}
			</div>
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
		</section>
		{#if createError}
			<p class="note err" role="alert">
				<Icon name="alert" size={18} />
				<span>Could not create the phone connection. Check your connection and try again.</span>
			</p>
		{/if}
		<div class="actions">
			<button type="button" class="primary" disabled={creating} onclick={create}>
				{creating ? 'Creating…' : createError ? 'Try again' : 'I have OwnTracks'}
			</button>
			{#if back}
				<button type="button" class="ghost" onclick={() => (step = back)}>Back</button>
			{/if}
		</div>
	{:else if step === 'setup' && created && platform}
		<p class="note warn" role="note">
			<Icon name="alert" size={18} />
			<span>
				The phone password is a secret and is shown <strong>only once</strong>. Finish setup before
				you leave this screen.
			</span>
		</p>

		{#if platform === 'ios'}
			<section class="card" data-testid="ios-enable">
				<h3 class="t-body-strong">1. Allow setup links in OwnTracks</h3>
				<p>
					Open OwnTracks, then <strong>Settings → Advanced</strong> and turn on
					<strong>Allow remote configuration by URL</strong> (external configuration). iPhones keep this
					off by default and it cannot be switched on by a link.
				</p>
			</section>
		{/if}

		<section class="card">
			<h3 class="t-body-strong">
				{platform === 'ios' ? '2. Open the setup link' : 'Open the setup link'}
			</h3>
			<!-- eslint-disable svelte/no-navigation-without-resolve -- owntracks:// deep link, validated by isOwnTracksLink -->
			{#if canOpen}
				<a class="primary" href={created.config_url} data-testid="open-owntracks">
					Open in OwnTracks
				</a>
			{/if}
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
			<p class="t-label sub">
				Setting up a different phone? Scan this code with its camera{platform === 'ios'
					? ' after enabling the setting above'
					: ''}.
			</p>
			<div class="qr"><QrCode text={created.config_url} label="OwnTracks setup QR code" /></div>
		</section>

		<details class="card manual" open={platform === 'ios'}>
			<summary>
				{platform === 'ios' ? '3. Or enter it by hand' : 'Enter it by hand instead'}
			</summary>
			<p class="t-label sub">
				In OwnTracks open <strong>Settings → Connection</strong> and set these values.
			</p>
			<dl>
				{#each fields as f (f.key)}
					<div class="kv">
						<dt>{f.label}</dt>
						<dd>
							<code class="mono val">
								{f.secret && !showSecret ? '•'.repeat(12) : f.value}
							</code>
							{#if f.secret}
								<button
									type="button"
									class="icon"
									aria-label={showSecret ? 'Hide password' : 'Show password'}
									onclick={() => (showSecret = !showSecret)}
								>
									<Icon name={showSecret ? 'eye-off' : 'eye'} size={20} />
								</button>
							{/if}
							<button
								type="button"
								class="icon"
								aria-label="Copy {f.label}"
								onclick={() => copy(f.value, f.label)}
							>
								<Icon name="copy" size={20} />
							</button>
						</dd>
					</div>
				{/each}
			</dl>
			{#if toggles.length}
				<p class="t-label sub">Then switch on:</p>
				<ul class="toggles">
					{#each toggles as t (t.label)}
						<li><span>{t.label}</span> <strong>{t.value}</strong></li>
					{/each}
				</ul>
			{/if}
		</details>

		<div class="actions">
			<button type="button" class="primary" onclick={startWaiting} data-testid="setup-done">
				I have set it up
			</button>
		</div>
	{:else if step === 'waiting'}
		{#if revoked}
			<p class="note err" role="alert">
				<Icon name="alert" size={18} />
				<span>
					This phone connection was revoked or replaced before it sent a location. Start again to
					get a new setup.
				</span>
			</p>
			<div class="actions">
				<button type="button" class="primary" onclick={restart}>Start again</button>
			</div>
		{:else}
			<section class="card" aria-live="polite">
				<div class="spin" aria-hidden="true"></div>
				<p>
					Open <strong>OwnTracks</strong> on your phone and tap the <strong>publish</strong>
					(upload) button to send a first location. This screen updates by itself.
				</p>
				{#if platform === 'ios'}
					<p class="t-label sub">
						On iPhone, also set monitoring to <strong>Significant</strong> or <strong>Move</strong> so
						OwnTracks keeps reporting in the background.
					</p>
				{/if}
			</section>
			<div class="actions">
				<button type="button" class="ghost" onclick={() => (step = 'setup')}>
					Show setup again
				</button>
			</div>
		{/if}
	{:else if step === 'done'}
		<section class="card ok" data-testid="done">
			<Icon name="check" size={40} />
			<p>Your first location arrived. {created?.device_token.label ?? 'Your phone'} is sharing.</p>
		</section>
		<div class="actions">
			<button type="button" class="primary" onclick={showMe}>Show me on the map</button>
			<a class="ghost" href={resolve('/settings')}>Back to settings</a>
		</div>
	{/if}
</Screen>

<style>
	.progress {
		color: var(--text-secondary);
		padding: 0 4px;
		margin-bottom: -8px;
	}
	h2 {
		padding: 0 4px;
	}
	.card {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		padding: 16px;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.sub {
		color: var(--text-secondary);
	}
	.plats {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
	}
	.plat {
		min-height: 64px;
		border-radius: var(--radius-overlay);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface-alt);
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 4px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	.plat.on {
		border-color: var(--accent);
		color: var(--text-primary);
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.field > span {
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
	}
	input:focus {
		border-color: var(--accent);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.note {
		display: flex;
		gap: 10px;
		align-items: flex-start;
		padding: 12px;
		border-radius: var(--radius-overlay);
		font-size: 14px;
	}
	.note :global(svg) {
		flex: none;
		margin-top: 1px;
	}
	.warn {
		background: var(--warn-tint, var(--bg-surface-alt));
		color: var(--warn-text);
		border: 1px solid var(--border-subtle);
	}
	.err {
		background: var(--err-tint);
		border: 1px solid var(--err-border);
		color: var(--err-text);
	}
	.actions {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.primary,
	.secondary,
	.ghost {
		min-height: 52px;
		padding: 0 20px;
		border-radius: var(--radius-pill);
		font-weight: 650;
		font-size: 16px;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
		text-align: center;
	}
	.primary {
		background: var(--accent);
		color: var(--text-on-accent);
	}
	.primary:active:not(:disabled) {
		background: var(--accent-deep);
	}
	.primary:disabled {
		opacity: 0.5;
	}
	.secondary {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		color: var(--text-primary);
	}
	.ghost {
		color: var(--accent-ink);
	}
	.links {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}
	.qr {
		display: grid;
		place-items: center;
	}
	.manual summary {
		min-height: 44px;
		display: flex;
		align-items: center;
		font-weight: 600;
		cursor: pointer;
	}
	dl {
		margin: 0;
		display: flex;
		flex-direction: column;
	}
	.kv {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: 8px 0;
		border-top: 1px solid var(--border-subtle);
	}
	dt {
		font-size: 12.5px;
		font-weight: 600;
		color: var(--text-secondary);
	}
	dd {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 4px;
	}
	.val {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 13px;
	}
	.icon {
		flex: none;
		width: 44px;
		height: 44px;
		display: grid;
		place-items: center;
		border-radius: 50%;
		color: var(--text-secondary);
	}
	.icon:active {
		background: var(--bg-surface-alt);
	}
	.toggles {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 6px;
	}
	.toggles li {
		display: flex;
		justify-content: space-between;
		min-height: 36px;
		align-items: center;
	}
	.ok {
		align-items: center;
		text-align: center;
		color: var(--ok-text);
	}
	.spin {
		align-self: center;
		width: 32px;
		height: 32px;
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
