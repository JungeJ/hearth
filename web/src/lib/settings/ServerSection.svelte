<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { APP_BASE } from '../pwa/push';
	import { app } from '../app/app.svelte';
	import { installGuide } from '../pwa/install.svelte';
	import Icon from '../ui/Icon.svelte';
	import { connectionText, hostOf } from './logic';
	import { measureLatency } from './settings';
	import './settings.css';

	const appVersion = __APP_VERSION__;
	// A static page served beside the app (web/static/privacy.html), not a SvelteKit route.
	const privacyHref = `${APP_BASE}/privacy.html`;
	let latency = $state<number | null>(null);
	const host = typeof location !== 'undefined' ? hostOf(location.origin) : '';
	const conn = $derived(connectionText(app.conn, latency));
	const serverVersion = $derived(app.me?.server?.version ?? null);

	onMount(() => {
		const probe = async () => {
			if (document.visibilityState === 'visible') latency = await measureLatency();
		};
		void probe();
		const t = setInterval(() => void probe(), 30_000);
		return () => clearInterval(t);
	});
</script>

<h2 class="t-micro sg-head">Server &amp; app</h2>
<section class="sg" aria-label="Server and app" data-testid="server-section">
	<div class="sr" data-testid="server-row">
		<span class="sl">
			<Icon name="server" size={20} />
			<span class="stack">
				<span>{host}</span>
				<span class="t-label sub">
					{serverVersion ? `Server ${serverVersion}` : 'Server version unavailable'}
				</span>
			</span>
		</span>
		<span class="pill" data-tone={conn.tone} data-testid="server-conn">{conn.text}</span>
	</div>
	<div class="sr">
		<span class="sl"><Icon name="info" size={20} /> App version</span>
		<span class="val t-label" data-testid="app-version">{appVersion}</span>
	</div>
	<button type="button" class="sr link" onclick={() => installGuide.open(true)}>
		<span class="sl"><Icon name="install" size={20} /> Add Hearth to your Home Screen</span>
		<Icon name="forward" size={18} />
	</button>
	<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- static page, not a route -->
	<a class="sr link" href={privacyHref} target="_blank" rel="noopener" data-testid="open-privacy">
		<span class="sl"><Icon name="info" size={20} /> Privacy policy</span>
		<Icon name="forward" size={18} />
	</a>
	<a class="sr link" href={resolve('/settings/diagnostics')} data-testid="open-diagnostics">
		<span class="sl"><Icon name="info" size={20} /> Diagnostics</span>
		<Icon name="forward" size={18} />
	</a>
</section>
