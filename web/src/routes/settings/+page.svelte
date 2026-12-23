<script lang="ts">
	import { theme, type ThemePref } from '#lib/app/theme.svelte.ts';
	import MapSection from '#lib/map/MapSection.svelte';
	import FamilySection from '#lib/family/FamilySection.svelte';
	import PhonesSection from '#lib/phones/PhonesSection.svelte';
	import NotificationsSection from '#lib/push/NotificationsSection.svelte';
	import DangerZone from '#lib/settings/DangerZone.svelte';
	import ProfileSection from '#lib/settings/ProfileSection.svelte';
	import ServerSection from '#lib/settings/ServerSection.svelte';
	import SharingSection from '#lib/settings/SharingSection.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Screen from '#lib/ui/Screen.svelte';
	import '#lib/settings/settings.css';

	const prefs: { v: ThemePref; label: string }[] = [
		{ v: 'system', label: 'System' },
		{ v: 'light', label: 'Light' },
		{ v: 'dark', label: 'Dark' }
	];
</script>

<svelte:head><title>Settings · Hearth</title></svelte:head>

<Screen title="Settings">
	<SharingSection />

	<FamilySection />

	<ProfileSection />

	<NotificationsSection />

	<PhonesSection />

	<h2 class="t-micro sg-head">Appearance</h2>
	<section class="sg">
		<div class="sr">
			<span class="sl">
				<Icon name={theme.mode === 'dark' ? 'moon' : 'sun'} size={20} /> Theme
			</span>
			<div class="seg" role="radiogroup" aria-label="Theme">
				{#each prefs as p (p.v)}
					<button
						type="button"
						role="radio"
						aria-checked={theme.pref === p.v}
						class:on={theme.pref === p.v}
						onclick={() => theme.set(p.v)}
					>
						{p.label}
					</button>
				{/each}
			</div>
		</div>
	</section>

	<MapSection />

	<ServerSection />

	<DangerZone />
</Screen>
