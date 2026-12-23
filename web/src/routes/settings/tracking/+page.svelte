<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import { app } from '#lib/app/app.svelte.ts';
	import { platformName } from '#lib/phones/logic.ts';
	import {
		BATTERY_NOTE,
		FIELDS,
		LIVE_HOURS,
		PRESETS,
		draftChanged,
		draftErrors,
		customBody,
		fieldNote,
		liveLabel,
		liveLeft,
		platformNote,
		presetBody,
		presetTitle,
		statusHint,
		statusLine,
		toDraft,
		type Preset
	} from '#lib/tracking/logic.ts';
	import { tracking } from '#lib/tracking/tracking.svelte.ts';
	import { phones } from '#lib/phones/phones.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Screen from '#lib/ui/Screen.svelte';
	import TextField from '#lib/ui/TextField.svelte';
	import { toasts } from '#lib/ui/toast.svelte.ts';

	const id = $derived(page.url.searchParams.get('id') ?? '');
	const d = $derived(tracking.data);
	const label = $derived(phones.list.find((p) => p.id === id)?.label ?? 'Your phone');
	const tz = $derived(app.self?.user.tz || undefined);

	let liveHours = $state<(typeof LIVE_HOURS)[number]>(2);
	let advanced = $state(false);
	let draft = $state<Record<string, string>>({});
	let touched = $state(false);

	onMount(() => {
		tracking.reset();
		void phones.load();
		void tracking.load(id);
		const t = setInterval(() => {
			if (document.visibilityState === 'visible' && !tracking.saving) void tracking.load(id);
		}, 10_000);
		return () => clearInterval(t);
	});

	// Keep the Advanced fields in step with the server until the user starts typing.
	$effect(() => {
		if (d && !touched) draft = toDraft(d.settings);
	});

	const errors = $derived(d ? draftErrors(draft, d.limits) : {});
	const dirty = $derived(d ? draftChanged(draft, d.settings) : false);
	const live = $derived(d ? liveLeft(d.live_until, app.now) : null);

	async function choose(p: Preset) {
		if (tracking.saving) return;
		touched = false;
		if (await tracking.save(id, presetBody(p, liveHours))) {
			toasts.show(`${presetTitle(p)} set — your phone picks it up on its next check-in`);
		}
	}

	async function saveCustom() {
		if (Object.keys(errors).length || !dirty) return;
		if (await tracking.save(id, customBody(draft))) {
			touched = false;
			toasts.show('Custom settings saved');
		}
	}

	async function resetBalanced() {
		touched = false;
		if (await tracking.save(id, presetBody('balanced'))) toasts.show('Back to Balanced');
	}
</script>

<svelte:head><title>Tracking · Hearth</title></svelte:head>

<Screen title="Tracking">
	<p class="t-body sub" data-testid="tracking-phone">
		How often <strong>{label}</strong>
		{#if d}({platformName(d.platform)}){/if} reports its location. Hearth sends the change to OwnTracks
		for you; nothing to open on the phone.
	</p>

	{#if tracking.failed && !d}
		<p class="card t-label sub">Could not load this phone’s settings. It may have been revoked.</p>
	{:else if !d}
		<div class="skeleton" style="height:240px"></div>
	{:else}
		<section class="card status" data-testid="tracking-status" data-state={d.status.state}>
			<span class="dot"></span>
			<div>
				<strong data-testid="tracking-status-line">{statusLine(d.status, tz)}</strong>
				<span class="t-label sub">{statusHint(d.status)}</span>
			</div>
		</section>

		<h2 class="t-micro head">Preset</h2>
		<section class="presets" aria-label="Presets">
			{#each PRESETS as p (p.id)}
				<button
					type="button"
					class="preset"
					class:on={d.preset === p.id}
					aria-pressed={d.preset === p.id}
					data-testid="preset-{p.id}"
					disabled={tracking.saving}
					onclick={() => choose(p.id)}
				>
					<span class="ptop">
						<strong>{p.title}</strong>
						{#if d.preset === p.id}<Icon name="check" size={18} stroke={3} />{/if}
					</span>
					<span class="t-label sub">{p.summary}</span>
					<span class="t-label note">{p.note}</span>
				</button>
			{/each}
			<div class="preset livecard" class:on={d.preset === 'live'} data-testid="preset-live">
				<span class="ptop">
					<strong>Live</strong>
					{#if d.preset === 'live'}<Icon name="check" size={18} stroke={3} />{/if}
				</span>
				<span class="t-label sub">
					{#if live}{live}{:else}Continuous tracking for a while{/if}
				</span>
				<span class="t-label note">{BATTERY_NOTE}</span>
				<div class="hours" role="group" aria-label="Live for">
					{#each LIVE_HOURS as h (h)}
						<button
							type="button"
							class="hour"
							class:on={liveHours === h}
							aria-pressed={liveHours === h}
							data-testid="live-hours-{h}"
							onclick={() => (liveHours = h)}
						>
							{liveLabel(h)}
						</button>
					{/each}
				</div>
				<Button
					variant={d.preset === 'live' ? 'tonal' : 'primary'}
					busy={tracking.saving}
					data-testid="live-start"
					onclick={() => choose('live')}
				>
					{d.preset === 'live' ? 'Restart' : 'Start'} Live for {liveLabel(liveHours)}
				</Button>
			</div>
		</section>

		<p class="t-label sub plat" data-testid="tracking-platform-note">{platformNote(d.platform)}</p>

		<button
			type="button"
			class="adv-toggle"
			aria-expanded={advanced}
			data-testid="advanced-toggle"
			onclick={() => (advanced = !advanced)}
		>
			<span>Advanced{d.preset === 'custom' ? ' · in use' : ''}</span>
			<span class="chev" class:open={advanced}><Icon name="forward" size={18} /></span>
		</button>
		{#if advanced}
			<section class="card adv" data-testid="advanced">
				{#each FIELDS as f (f.key)}
					{@const note = fieldNote(f, d.platform)}
					<TextField
						label="{f.label}{f.unit ? ` (${f.unit})` : ''}"
						type="number"
						inputmode="numeric"
						min={d.limits[f.key]?.min}
						max={d.limits[f.key]?.max}
						data-testid="field-{f.key}"
						bind:value={draft[f.key]}
						oninput={() => (touched = true)}
						error={errors[f.key] ?? null}
						hint="{f.hint} · {d.limits[f.key]?.min}–{d.limits[f.key]?.max}{note
							? ` · ${note}`
							: ''}"
					/>
				{/each}
				<Button
					disabled={!dirty || Object.keys(errors).length > 0}
					busy={tracking.saving}
					data-testid="save-custom"
					onclick={saveCustom}
				>
					Save custom settings
				</Button>
				<Button variant="ghost" data-testid="reset-balanced" onclick={resetBalanced}>
					Reset to Balanced
				</Button>
			</section>
		{/if}
	{/if}

	<Button variant="ghost" href={resolve('/settings')}>Back to settings</Button>
</Screen>

<style>
	.sub {
		color: var(--text-secondary);
	}
	p.sub {
		padding: 0 4px;
	}
	.head {
		color: var(--text-secondary);
		padding: 8px 8px 0;
		margin-bottom: -8px;
	}
	.card {
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		padding: 14px 16px;
		display: flex;
		flex-direction: column;
		gap: 12px;
	}
	.status {
		flex-direction: row;
		align-items: center;
		gap: 14px;
	}
	.status > div {
		display: flex;
		flex-direction: column;
	}
	.dot {
		flex: none;
		width: 14px;
		height: 14px;
		border-radius: 50%;
		background: var(--warn);
		box-shadow: 0 0 0 5px var(--warn-tint);
	}
	.status[data-state='sent'] .dot {
		background: var(--accent);
		box-shadow: 0 0 0 5px var(--accent-tint);
	}
	.status[data-state='active'] .dot {
		background: var(--ok);
		box-shadow: 0 0 0 5px var(--ok-tint);
	}
	.presets {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}
	.preset {
		display: flex;
		flex-direction: column;
		align-items: stretch;
		gap: 4px;
		text-align: left;
		padding: 14px 16px;
		min-height: 44px;
		background: var(--bg-surface);
		border: 1.5px solid var(--border-subtle);
		border-radius: var(--radius-card);
		color: var(--text-primary);
	}
	.preset.on {
		border-color: var(--accent);
		background: var(--accent-tint);
	}
	.preset:not(.livecard):active {
		background: var(--bg-surface-alt);
	}
	.ptop {
		display: flex;
		justify-content: space-between;
		align-items: center;
		color: var(--text-primary);
	}
	.preset.on .ptop {
		color: var(--accent-ink);
	}
	.note {
		color: var(--text-muted);
	}
	.livecard {
		gap: 8px;
	}
	.hours {
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		gap: 8px;
		margin-top: 4px;
	}
	.hour {
		height: 44px;
		border-radius: var(--radius-pill);
		border: 1px solid var(--border-subtle);
		background: var(--bg-surface);
		font-weight: 600;
		color: var(--text-secondary);
	}
	.hour.on {
		background: var(--text-primary);
		border-color: var(--text-primary);
		color: var(--bg-surface);
	}
	.plat {
		padding: 0 4px;
	}
	.chev {
		display: inline-grid;
		transition: transform 0.2s;
	}
	.chev.open {
		transform: rotate(90deg);
	}
	.adv-toggle {
		display: flex;
		align-items: center;
		justify-content: space-between;
		min-height: 52px;
		padding: 0 16px;
		background: var(--bg-surface);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-card);
		font-weight: 600;
		color: var(--text-primary);
	}
</style>
