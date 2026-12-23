<script lang="ts">
	import { onMount } from 'svelte';
	import { installGuide } from '../pwa/install.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Switch from '../ui/Switch.svelte';
	import { toasts } from '../ui/toast.svelte';
	import '../settings/settings.css';
	import { PREF_ROWS, statusCopy, type PushPrefs } from './logic';
	import { push } from './push.svelte';

	onMount(() => void push.load());

	const status = $derived(push.status);
	const copy = $derived(statusCopy(status, push.env.platform));

	async function toggle(on: boolean) {
		const err = on ? await push.enable() : await push.disable();
		if (err) toasts.show(err);
		else if (on && push.status === 'on') toasts.show('Notifications are on');
	}

	async function pref(key: keyof PushPrefs, v: boolean) {
		if (!(await push.setPref(key, v))) toasts.show('Couldn’t save — check your connection.');
	}
</script>

{#if push.loaded && status !== 'no-server'}
	<h2 class="t-micro sg-head">Notifications</h2>
	<section class="sg" aria-label="Notifications" data-testid="notifications-section">
		{#if status === 'on' || status === 'off'}
			<div class="sr">
				<span class="sl">
					<Icon name="bell" size={20} />
					<span class="stack">
						<span>Notify me on this device</span>
						<span class="t-label sub" data-testid="push-hint">
							{status === 'on'
								? copy.body
								: 'Arrivals, pings and low batteries, even when Hearth is closed.'}
						</span>
					</span>
				</span>
				<Switch
					checked={status === 'on'}
					label="Notify me on this device"
					disabled={push.busy}
					onchange={toggle}
					data-testid="push-switch"
				/>
			</div>
			{#if status === 'on'}
				{#each PREF_ROWS as r (r.key)}
					<div class="sr">
						<span class="sl">
							<span class="stack">
								<span>{r.label}</span>
								<span class="t-label sub">{r.hint}</span>
							</span>
						</span>
						<Switch
							checked={push.prefs[r.key]}
							label={r.label}
							onchange={(v: boolean) => pref(r.key, v)}
							data-testid="push-pref-{r.key}"
						/>
					</div>
				{/each}
			{/if}
		{:else}
			<div class="sr col" data-testid="push-blocked" data-status={status}>
				<span class="sl">
					<Icon name={status === 'needs-install' ? 'install' : 'bell'} size={20} />
					<span class="stack">
						<span>{copy.title}</span>
						<span class="t-label sub">{copy.body}</span>
					</span>
				</span>
				{#if status === 'needs-install'}
					<Button
						variant="tonal"
						onclick={() => installGuide.open(true)}
						data-testid="push-install"
					>
						Show me how
					</Button>
				{/if}
			</div>
		{/if}
	</section>
{/if}
