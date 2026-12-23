<script lang="ts">
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import Icon from './Icon.svelte';
	import type { IconName } from './icons';

	let { unread = 0 }: { unread?: number } = $props();

	const tabs: {
		href: '/' | '/activity' | '/places' | '/settings';
		label: string;
		icon: IconName;
	}[] = [
		{ href: '/', label: 'Map', icon: 'map' },
		{ href: '/activity', label: 'Activity', icon: 'bell' },
		{ href: '/places', label: 'Places', icon: 'pin' },
		{ href: '/settings', label: 'Settings', icon: 'settings' }
	];

	function isActive(href: string) {
		const p = page.url.pathname.replace(/^\/app/, '') || '/';
		if (href === '/') return p === '/' || p.startsWith('/member');
		return p.startsWith(href);
	}
</script>

<nav class="tabbar" aria-label="Main">
	{#each tabs as t (t.href)}
		{@const active = isActive(t.href)}
		<a
			class="tab"
			class:active
			href={resolve(t.href)}
			aria-current={active ? 'page' : undefined}
			data-sveltekit-noscroll
		>
			<span class="pill">
				<Icon name={t.icon} size={22} stroke={active ? 2.2 : 1.9} />
				{#if t.href === '/activity' && unread > 0}
					<span class="badge tabular" aria-label="{unread} unread">
						{unread > 9 ? '9+' : unread}
					</span>
				{/if}
			</span>
			<span class="label">{t.label}</span>
		</a>
	{/each}
</nav>

<style>
	.tabbar {
		position: fixed;
		left: 0;
		right: 0;
		bottom: 0;
		z-index: 40;
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		height: calc(var(--tabbar-h) + env(safe-area-inset-bottom));
		padding: 6px max(8px, env(safe-area-inset-left)) env(safe-area-inset-bottom)
			max(8px, env(safe-area-inset-right));
		background: color-mix(in srgb, var(--bg-surface) 92%, transparent);
		-webkit-backdrop-filter: saturate(1.6) blur(20px);
		backdrop-filter: saturate(1.6) blur(20px);
		border-top: 1px solid var(--border-subtle);
	}
	.tab {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: flex-start;
		gap: 3px;
		padding-top: 2px;
		color: var(--text-secondary);
		min-height: 48px;
	}
	.pill {
		position: relative;
		width: 60px;
		height: 32px;
		border-radius: var(--radius-pill);
		display: grid;
		place-items: center;
		transition:
			background-color var(--dur-fast) var(--ease-out),
			transform var(--dur-fast) var(--ease-out);
	}
	.tab:active .pill {
		transform: scale(0.92);
	}
	.active .pill {
		background: var(--accent-tint);
		color: var(--accent-ink);
	}
	.label {
		font: var(--type-label);
		font-size: 11.5px;
	}
	.active .label {
		color: var(--text-primary);
		font-weight: 700;
	}
	.badge {
		position: absolute;
		top: -1px;
		right: 10px;
		min-width: 18px;
		height: 18px;
		padding: 0 5px;
		border-radius: 999px;
		background: var(--err);
		color: #fff;
		font-size: 10.5px;
		font-weight: 700;
		display: grid;
		place-items: center;
		border: 2px solid var(--bg-surface);
	}
</style>
