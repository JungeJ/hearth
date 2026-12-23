<script lang="ts">
	import { onMount } from 'svelte';
	import { installGuide } from '../pwa/install.svelte';
	import Button from '../ui/Button.svelte';
	import Icon from '../ui/Icon.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { statusCopy } from './logic';
	import { push } from './push.svelte';

	// Onboarding step after the first sign-in / join: offered once per device, only
	// from a button (iOS needs the user gesture), never on top of the Add-to-Home-Screen guide.
	let open = $state(false);

	onMount(() => {
		void push.load().then(() => {
			if (push.asked || installGuide.visible) return;
			if (push.status === 'off' || push.status === 'needs-install') {
				setTimeout(() => {
					if (!installGuide.visible) open = true;
				}, 2200);
			}
		});
	});

	function later() {
		open = false;
		push.markAsked();
	}

	async function enable() {
		if (push.status === 'needs-install') {
			later();
			installGuide.open(true);
			return;
		}
		const err = await push.enable();
		open = false;
		push.markAsked();
		if (err) toasts.show(err);
		else if (push.status === 'on') toasts.show('Notifications are on');
	}

	const needsInstall = $derived(push.status === 'needs-install');
	const copy = $derived(statusCopy(push.status, push.env.platform));
</script>

<Sheet
	{open}
	title="Get notified when your family arrives or asks where you are"
	onclose={later}
	data-testid="push-prompt"
>
	<div class="body">
		<span class="ic"><Icon name="bell" size={26} /></span>
		<p>
			{needsInstall
				? `${copy.title}. ${copy.body}`
				: 'Hearth tells you when someone arrives or leaves, when a phone is running low, and when someone asks where you are. Nothing else.'}
		</p>
	</div>
	{#snippet actions()}
		<Button onclick={enable} busy={push.busy} data-testid="push-prompt-enable">
			{needsInstall ? 'Show me how' : 'Turn on notifications'}
		</Button>
		<Button variant="ghost" onclick={later} data-testid="push-prompt-later">Not now</Button>
	{/snippet}
</Sheet>

<style>
	.body {
		display: flex;
		gap: 14px;
		align-items: flex-start;
	}
	.ic {
		flex: none;
		width: 48px;
		height: 48px;
		border-radius: 50%;
		display: grid;
		place-items: center;
		background: var(--accent-tint);
		color: var(--accent-ink);
	}
	p {
		margin: 0;
		color: var(--text-secondary);
	}
</style>
