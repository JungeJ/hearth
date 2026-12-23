<script lang="ts">
	import { onMount } from 'svelte';
	import { fade, fly } from 'svelte/transition';
	import { theme } from '../app/theme.svelte';
	import appIcon from '../assets/illo/icon-app.svg';
	import Icon from '../ui/Icon.svelte';
	import { installGuide as g, isStandalone } from './install.svelte';

	onMount(() => g.init());
	const d = $derived(theme.reducedMotion ? 0 : 280);
</script>

{#if g.visible}
	<div
		class="scrim"
		role="presentation"
		onclick={() => g.dismiss()}
		transition:fade={{ duration: d }}
	></div>
	<div
		class="sheet"
		role="dialog"
		aria-modal="true"
		aria-labelledby="ig-title"
		transition:fly={{ y: 400, duration: d, opacity: 1 }}
	>
		<span class="handle" aria-hidden="true"></span>
		<div class="hero">
			<img src={appIcon} alt="" width="64" height="64" />
			<div>
				<h2 id="ig-title" class="t-headline">Put Hearth on your Home Screen</h2>
				<p>It opens full-screen like a native app, starts instantly and can notify you.</p>
			</div>
		</div>

		{#if isStandalone()}
			<p class="done">
				<Icon name="check" size={18} /> Hearth is already installed on this device.
			</p>
		{:else if g.platform === 'ios'}
			<ol class="steps">
				<li>
					<span class="n">1</span>
					<span>Tap <strong>Share</strong> in Safari’s toolbar</span>
					<span class="key"><Icon name="share" size={18} /></span>
				</li>
				<li>
					<span class="n">2</span>
					<span>Scroll and choose <strong>Add to Home Screen</strong></span>
					<span class="key"><Icon name="add-square" size={18} /></span>
				</li>
				<li>
					<span class="n">3</span>
					<span>Tap <strong>Add</strong>, then open Hearth from your Home Screen</span>
				</li>
			</ol>
		{:else if g.canPrompt}
			<button type="button" class="primary" onclick={() => g.prompt()}>
				<Icon name="install" size={20} /> Install Hearth
			</button>
		{:else}
			<ol class="steps">
				<li>
					<span class="n">1</span>
					<span>Open the browser menu <strong>⋮</strong></span>
				</li>
				<li>
					<span class="n">2</span>
					<span>Choose <strong>Install app</strong> or <strong>Add to Home screen</strong></span>
					<span class="key"><Icon name="install" size={18} /></span>
				</li>
			</ol>
		{/if}
		<button type="button" class="later" onclick={() => g.dismiss()}>Not now</button>
	</div>
{/if}

<style>
	.scrim {
		position: fixed;
		inset: 0;
		z-index: 90;
		background: var(--scrim);
		-webkit-backdrop-filter: blur(2px);
		backdrop-filter: blur(2px);
	}
	.sheet {
		position: fixed;
		left: 0;
		right: 0;
		bottom: 0;
		z-index: 91;
		max-width: 560px;
		margin: 0 auto;
		display: flex;
		flex-direction: column;
		gap: 16px;
		padding: 10px 20px calc(env(safe-area-inset-bottom) + 16px);
		background: var(--bg-surface);
		border-radius: var(--radius-sheet) var(--radius-sheet) 0 0;
		box-shadow: var(--shadow-sheet);
	}
	.handle {
		align-self: center;
		width: 36px;
		height: 4px;
		border-radius: 2px;
		background: var(--border-strong);
	}
	.hero {
		display: flex;
		gap: 14px;
		align-items: center;
	}
	.hero img {
		border-radius: 15px;
		flex: none;
	}
	.hero p {
		color: var(--text-secondary);
		margin-top: 2px;
	}
	.steps {
		list-style: none;
		display: flex;
		flex-direction: column;
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		overflow: hidden;
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 12px 14px;
		min-height: 56px;
	}
	.steps li + li {
		border-top: 1px solid var(--border-subtle);
	}
	.steps li > span:nth-child(2) {
		flex: 1;
	}
	.n {
		width: 26px;
		height: 26px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		color: var(--accent-ink);
		font-weight: 700;
		font-size: 13px;
		flex: none;
	}
	.key {
		width: 36px;
		height: 36px;
		border-radius: 10px;
		display: grid;
		place-items: center;
		background: var(--bg-surface-alt);
		color: var(--web);
	}
	.primary {
		height: 52px;
		border-radius: var(--radius-pill);
		background: var(--accent);
		color: var(--text-on-accent);
		font: var(--type-body-strong);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 8px;
	}
	.later {
		height: 44px;
		color: var(--text-secondary);
		font-weight: 600;
	}
	.done {
		display: flex;
		gap: 8px;
		align-items: center;
		color: var(--ok-text);
	}
</style>
