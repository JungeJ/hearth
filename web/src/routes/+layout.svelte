<script lang="ts">
	import '@fontsource-variable/inter';
	import '#lib/design/tokens.css';
	import '#lib/design/base.css';
	import { onMount } from 'svelte';
	import { goto, onNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import type { LayoutProps } from './$types';
	import { app } from '#lib/app/app.svelte.ts';
	import { theme } from '#lib/app/theme.svelte.ts';
	import { loadEngine } from '#lib/map/load.ts';
	import MapHome from '#lib/home/MapHome.svelte';
	import TabBar from '#lib/ui/TabBar.svelte';
	import Toaster from '#lib/ui/Toaster.svelte';
	import UpdateToast from '#lib/pwa/UpdateToast.svelte';
	import FirstRun from '#lib/family/FirstRun.svelte';
	import { postAuthTarget, safeNext } from '#lib/family/logic.ts';
	import InstallGuide from '#lib/pwa/InstallGuide.svelte';
	import { APP_BASE } from '#lib/pwa/push.ts';
	import { listenForNavigation } from '#lib/pwa/messages.ts';
	import PushPrompt from '#lib/push/PushPrompt.svelte';
	import Goodbye from '#lib/settings/Goodbye.svelte';

	let { children }: LayoutProps = $props();

	const path = $derived(page.url.pathname.replace(/^\/app/, '') || '/');
	const isLogin = $derived(path.startsWith('/login'));
	const isJoin = $derived(path.startsWith('/join'));
	const onMap = $derived(path === '/' || path === '');

	onMount(() => {
		theme.init();
		document.documentElement.dataset.standalone = String(
			matchMedia('(display-mode: standalone)').matches ||
				(navigator as Navigator & { standalone?: boolean }).standalone === true
		);
		void app.start();
		// Start fetching the map chunk in parallel with the session restore.
		void loadEngine().catch(() => {});
		// Notification taps while the app is open arrive as service-worker messages (sw.ts).
		return listenForNavigation((p) => {
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- in-app path from our own worker
			goto(`${APP_BASE}${p}`).catch(() => {});
		});
	});

	$effect(() => {
		if (!app.ready || app.farewell !== null) return;
		if (!app.authed && !isLogin && !isJoin) {
			// Keep where the user was heading (e.g. a ping notification tap) through sign-in.
			const back = path !== '/' && path !== '' ? safeNext(path + page.url.search) : null;
			const to = back ? `${resolve('/login')}?next=${encodeURIComponent(back)}` : resolve('/login');
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved above
			goto(to, { replaceState: true }).catch(() => {});
		} else if (app.authed && isLogin) {
			// A join link's code survives sign-in / account creation: continue to the join step.
			const t = postAuthTarget(page.url.searchParams.get('code'));
			const next = safeNext(page.url.searchParams.get('next'));
			const dest =
				t.path === '/join'
					? `${resolve('/join')}?code=${t.code}`
					: next
						? `${APP_BASE}${next}`
						: resolve('/');
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved above
			goto(dest, { replaceState: true }).catch(() => {});
		}
	});

	// View Transitions API for screen changes; browsers without it just swap (CSS fades cover it).
	onNavigate((nav) => {
		if (!document.startViewTransition || theme.reducedMotion) return;
		if (nav.from?.url.pathname === nav.to?.url.pathname) return;
		return new Promise((done) => {
			const vt = document.startViewTransition(async () => {
				done();
				await nav.complete.catch(() => {});
			});
			// A newer navigation may skip this transition; that's expected, not an error.
			vt.ready.catch(() => {});
			vt.finished.catch(() => {});
			vt.updateCallbackDone.catch(() => {});
		});
	});
</script>

<svelte:head>
	<title>Hearth</title>
</svelte:head>

{#if app.farewell !== null}
	<Goodbye />
{:else if isLogin || (isJoin && app.ready && !app.authed)}
	{@render children()}
{:else if app.ready && app.authed && app.resolving}
	<div class="boot" role="status" aria-label="Loading"><span class="spin"></span></div>
{:else if app.ready && app.authed && app.noFamily}
	<!-- No family yet: never show the map shell with empty data. -->
	<div class="bare">
		{#if isJoin}{@render children()}{:else}<FirstRun />{/if}
	</div>
{:else if app.ready && app.authed}
	<div class="shell">
		<div class="stage" class:hidden={!onMap} aria-hidden={!onMap}>
			<MapHome visible={onMap} />
		</div>
		{#if !onMap}
			<div class="screen">{@render children()}</div>
		{/if}
	</div>
	<TabBar unread={app.fam.unread} />
	<InstallGuide />
	<PushPrompt />
{/if}
<UpdateToast />
<Toaster />

<style>
	:global(:root) {
		--tabbar-h: 62px;
	}
	.bare,
	.boot {
		position: fixed;
		inset: 0;
		overflow-y: auto;
		overscroll-behavior: contain;
		background: var(--bg-canvas);
	}
	.boot {
		display: grid;
		place-items: center;
	}
	.spin {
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
	.shell {
		position: fixed;
		inset: 0 0 calc(var(--tabbar-h) + env(safe-area-inset-bottom)) 0;
	}
	.stage {
		position: absolute;
		inset: 0;
	}
	.stage.hidden {
		visibility: hidden;
	}
	.screen {
		position: absolute;
		inset: 0;
		overflow-y: auto;
		overscroll-behavior: contain;
		-webkit-overflow-scrolling: touch;
		background: var(--bg-canvas);
		animation: screen-in var(--dur-base) var(--ease-out);
	}
	@keyframes screen-in {
		from {
			opacity: 0;
			transform: translateY(6px);
		}
	}
</style>
