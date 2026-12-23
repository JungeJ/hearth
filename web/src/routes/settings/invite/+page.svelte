<script lang="ts">
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import InviteCard from '#lib/family/InviteCard.svelte';
	import { canInvite } from '#lib/family/logic.ts';
	import Banner from '#lib/ui/Banner.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Screen from '#lib/ui/Screen.svelte';
</script>

<svelte:head><title>Invite your family · Hearth</title></svelte:head>

<Screen title="Invite your family">
	{#if app.family && canInvite(app.role)}
		<p class="t-body sub">
			Anyone with this code can join <strong>{app.family.name}</strong> and will see everyone’s location.
			Only share it with people you trust.
		</p>
		<InviteCard familyId={app.family.id} familyName={app.family.name} />
	{:else if app.family}
		<Banner variant="warn" icon="info" title="Only the family owner can invite people">
			Ask the owner of {app.family.name} to open Settings → Family → Invite.
		</Banner>
	{/if}
	<Button variant="ghost" href={resolve('/settings')}>Back to settings</Button>
</Screen>

<style>
	.sub {
		color: var(--text-secondary);
		padding: 0 4px;
	}
</style>
