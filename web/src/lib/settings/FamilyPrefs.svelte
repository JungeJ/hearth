<script lang="ts">
	import { app } from '../app/app.svelte';
	import { canInvite, validateFamilyName } from '../family/logic';
	import Icon from '../ui/Icon.svelte';
	import { toasts } from '../ui/toast.svelte';
	import { updateFamily } from './settings';
	import {
		THRESHOLD_MAX,
		THRESHOLD_MIN,
		THRESHOLD_STEP,
		KEEP_EVERYTHING_NOTE,
		isShortening,
		retentionChoices,
		retentionText,
		shortenBody,
		shortenTitle,
		thresholdLabel,
		thresholdState,
		thresholdToApi
	} from './logic';
	import Button from '../ui/Button.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import Switch from '../ui/Switch.svelte';
	import './settings.css';

	const fam = $derived(app.family);
	const owner = $derived(canInvite(app.role));

	let name = $state('');
	let nameErr = $state<string | null>(null);
	let savingName = $state(false);
	let on = $state(true);
	let value = $state(15);
	$effect(() => {
		if (!fam) return;
		name = fam.name;
		({ on, value } = thresholdState(fam.battery_alert_pct));
	});

	const pct = $derived(((value - THRESHOLD_MIN) / (THRESHOLD_MAX - THRESHOLD_MIN)) * 100);
	const dirty = $derived(!!fam && name.trim() !== fam.name);

	async function saveName() {
		if (!fam) return;
		nameErr = validateFamilyName(name);
		if (nameErr) return;
		savingName = true;
		const f = await updateFamily(fam.id, { name: name.trim() });
		savingName = false;
		if (!f) {
			nameErr = 'Could not rename — check your connection and try again.';
			return;
		}
		void app.refreshMe();
		toasts.show('Family renamed');
	}

	let pending = $state<number | null>(null);
	let savingRetention = $state(false);
	let picked = $state(30);
	$effect(() => {
		if (fam) picked = fam.retention_days;
	});

	function pickRetention(days: number) {
		if (!fam || days === fam.retention_days) return;
		if (isShortening(fam.retention_days, days)) {
			pending = days;
			return;
		}
		void saveRetention(days);
	}

	function cancelShorten() {
		pending = null;
		if (fam) picked = fam.retention_days;
	}

	async function saveRetention(days: number) {
		if (!fam) return;
		savingRetention = true;
		const f = await updateFamily(fam.id, { retention_days: days as 0 | 7 | 30 | 90 | 365 });
		savingRetention = false;
		pending = null;
		if (!f) {
			toasts.show('Couldn’t change how long history is kept — try again.');
			picked = fam.retention_days;
			return;
		}
		await app.refreshMe();
		toasts.show(
			days ? `History kept for ${retentionText(days).split(' · ')[0]}` : 'Keeping all history'
		);
	}

	async function saveThreshold() {
		if (!fam) return;
		const pctApi = thresholdToApi(on, value);
		if (pctApi === fam.battery_alert_pct) return;
		const f = await updateFamily(fam.id, { battery_alert_pct: pctApi });
		if (!f) {
			toasts.show('Couldn’t save the battery alert — try again.');
			({ on, value } = thresholdState(fam.battery_alert_pct));
			return;
		}
		void app.refreshMe();
		toasts.show(pctApi ? `Low-battery alert at ${pctApi}%` : 'Low-battery alerts off');
	}
</script>

{#if fam}
	<div class="sr col" data-testid="family-name-row">
		<label class="sl" for="fam-name"><Icon name="family" size={20} /> Family name</label>
		{#if owner}
			<div class="edit">
				<input
					id="fam-name"
					class="date-input"
					type="text"
					bind:value={name}
					maxlength="60"
					autocomplete="off"
					aria-invalid={nameErr ? 'true' : undefined}
					data-testid="family-name-input"
					oninput={() => (nameErr = null)}
					onkeydown={(e) => e.key === 'Enter' && dirty && saveName()}
				/>
				{#if dirty}
					<button
						type="button"
						class="mini primary"
						disabled={savingName}
						onclick={saveName}
						data-testid="family-name-save"
					>
						Save
					</button>
				{/if}
			</div>
			{#if nameErr}<span class="t-label err" role="alert">{nameErr}</span>{/if}
		{:else}
			<span class="t-label sub">{fam.name} · only the owner can rename the family</span>
		{/if}
	</div>

	<div class="sr col" data-testid="battery-row">
		<div class="line">
			<span class="sl"><Icon name="bolt" size={20} /> Low-battery alert</span>
			{#if owner}
				<Switch
					checked={on}
					label="Low-battery alerts"
					onchange={(v: boolean) => {
						on = v;
						void saveThreshold();
					}}
					data-testid="battery-switch"
				/>
			{:else}
				<span class="val">{thresholdLabel(fam.battery_alert_pct)}</span>
			{/if}
		</div>
		{#if owner}
			<div class="line">
				<input
					class="range"
					type="range"
					min={THRESHOLD_MIN}
					max={THRESHOLD_MAX}
					step={THRESHOLD_STEP}
					bind:value
					disabled={!on}
					style:--pct="{pct}%"
					aria-label="Low-battery alert threshold"
					aria-valuetext="{value}%"
					data-testid="battery-slider"
					onchange={saveThreshold}
				/>
				<output class="val read" data-testid="battery-value">{on ? `${value}%` : 'Off'}</output>
			</div>
		{/if}
		<span class="t-label sub">
			Everyone is told when a family member’s phone drops below this level.
		</span>
	</div>

	{#if owner}
		<div class="sr col" data-testid="retention-row">
			<label class="sl" for="fam-retention"><Icon name="clock" size={20} /> History kept for</label>
			<select
				id="fam-retention"
				class="date-input select"
				bind:value={picked}
				disabled={savingRetention}
				data-testid="retention-select"
				onchange={() => pickRetention(picked)}
			>
				{#each retentionChoices(fam.retention_days) as o (o.v)}
					<option value={o.v}>{o.label}</option>
				{/each}
			</select>
			<span class="t-label sub" data-testid="retention-text">
				{retentionText(fam.retention_days)}
			</span>
			{#if fam.retention_days === 0}
				<span class="t-label sub" data-testid="retention-note">{KEEP_EVERYTHING_NOTE}</span>
			{/if}
		</div>
	{:else}
		<div class="sr" data-testid="retention-row">
			<span class="sl">
				<Icon name="clock" size={20} />
				<span class="stack">
					<span>History retention</span>
					<span class="t-label sub" data-testid="retention-text">
						{retentionText(fam.retention_days)}
					</span>
				</span>
			</span>
		</div>
	{/if}

	<Sheet
		open={pending !== null}
		title={pending !== null ? shortenTitle(pending) : ''}
		onclose={cancelShorten}
		data-testid="retention-sheet"
	>
		<p>{pending !== null ? shortenBody(pending) : ''}</p>
		{#snippet actions()}
			<Button
				variant="danger"
				busy={savingRetention}
				onclick={() => pending !== null && saveRetention(pending)}
				data-testid="retention-confirm"
			>
				Shorten history
			</Button>
			<Button variant="ghost" onclick={cancelShorten}>Cancel</Button>
		{/snippet}
	</Sheet>
{/if}

<style>
	.edit,
	.line {
		display: flex;
		align-items: center;
		gap: 10px;
	}
	.line {
		justify-content: space-between;
	}
	.read {
		min-width: 44px;
		text-align: right;
		font-weight: 650;
		color: var(--text-primary);
	}
	.select {
		appearance: auto;
		width: 100%;
	}
	.err {
		color: var(--err-text);
	}
</style>
