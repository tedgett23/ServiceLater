<script lang="ts">
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { when } from '$lib/format';
	import QueryEditor from './QueryEditor.svelte';
	import WebhookSettings from './WebhookSettings.svelte';
	import type { Schedule, Step, Webhook, WorkflowActivity, WorkflowDef } from './workflow';

	/**
	 * The workflow's own settings, beside the canvas: its first step, its schedule and webhook, what its steps may do as
	 * the app, and where its runs are now. Changes go to the builder's copy (bound), which reports them with onchange.
	 */
	let {
		def,
		steps,
		editable,
		activity = null,
		start = $bindable(),
		schedule = $bindable(),
		webhook = $bindable(),
		onchange,
		onclose
	}: {
		def: WorkflowDef;
		steps: Step[];
		editable: boolean;
		activity?: WorkflowActivity | null;
		start: string;
		schedule: Schedule | null;
		webhook: Webhook | null;
		onchange: () => void;
		onclose: () => void;
	} = $props();
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<aside class="sheet" aria-label="Workflow settings" onkeydown={(e) => e.key === 'Escape' && onclose()}>
	<div class="top"><button type="button" class="btn close" aria-label="Close the settings" onclick={onclose}>✕</button></div>
	<h2>{def.name}</h2>
	<dl>
		<div><dt>App</dt><dd>{def.app}</dd></div>
		<div><dt>For</dt><dd>{lifecycle.typeLabel(def.record_type)} records</dd></div>
		<div><dt>Steps</dt><dd>{steps.length}</dd></div>
	</dl>
	<div class="field">
		<label for="wf-start">Starts with</label>
		<select id="wf-start" bind:value={start} disabled={!editable} onchange={() => onchange()}>
			{#each steps as s (s.id)}<option value={s.id}>{s.id}</option>{/each}
		</select>
	</div>
	<fieldset class="schedule">
		<legend>Schedule</legend>
		<label class="check">
			<input type="checkbox" checked={!!schedule} disabled={!editable} onchange={(e) => ((schedule = e.currentTarget.checked ? { cron: '0 8 * * 1-5' } : null), onchange())} />
			Also start it by the clock
		</label>
		{#if schedule}
			<div class="field">
				<label for="wf-cron">When (cron)</label>
				<input id="wf-cron" value={schedule.cron} disabled={!editable} placeholder="0 8 * * 1-5" onchange={(e) => ((schedule = { ...schedule!, cron: e.currentTarget.value.trim() }), onchange())} />
				<small class="hint">Minute hour day month weekday: 0 8 * * 1-5 is 8:00 on weekdays; */15 * * * * every 15 minutes.</small>
			</div>
			<div class="field">
				<label for="wf-tz">Time zone</label>
				<input id="wf-tz" value={schedule.timezone ?? ''} disabled={!editable} placeholder="UTC, or Europe/London" onchange={(e) => ((schedule = { ...schedule!, timezone: e.currentTarget.value.trim() || undefined }), onchange())} />
			</div>
			<label class="check">
				<input type="checkbox" checked={!!schedule.for_each} disabled={!editable}
					onchange={(e) => ((schedule = { ...schedule!, for_each: e.currentTarget.checked ? { type: def.record_type, where: { state_category: { eq: { literal: 'open' } } } } : undefined }), onchange())} />
				Once for each {lifecycle.typeLabel(def.record_type).toLowerCase()} that matches
			</label>
			{#if schedule.for_each}
				<QueryEditor query={schedule.for_each} {editable} fixedType={def.record_type} idPrefix="wf-each" onchange={(q) => ((schedule = { ...schedule!, for_each: q }), onchange())} />
			{/if}
			<label class="check">
				<input type="checkbox" checked={schedule.overlap !== 'allow'} disabled={!editable}
					onchange={(e) => ((schedule = { ...schedule!, overlap: e.currentTarget.checked ? undefined : 'allow' }), onchange())} />
				Skip a time while the last run{schedule.for_each ? ' for that record' : ''} is still going
			</label>
			<p class="hint">Scheduled runs act as the {def.app} app, for nobody{schedule.for_each ? '' : ', with no record'}.</p>
		{/if}
	</fieldset>
	<WebhookSettings {def} {webhook} {editable} onchange={(h) => ((webhook = h), onchange())} />
	<p class="hint">
		Its steps act as the {def.app} app for whoever started it, so they can do only what the app may:
		{def.app_permissions?.length ? def.app_permissions.join(', ') : 'nothing on records'}.
	</p>
	<p class="hint">Click a step on the canvas to open it.</p>
	{#if activity}
		<section class="live" aria-labelledby="live-h">
			<h3 id="live-h">Running now</h3>
			{#if activity.in_flight.length === 0}
				<p class="hint">No runs are going.</p>
			{:else}
				<ul>
					{#each activity.in_flight as r (r.id)}
						<li>
							<a href="/runs/{r.id}">{r.reference ? `${r.reference} ${r.title}` : 'A run'}</a>
							<span class="hint">at {r.step}, {r.status === 'waiting' && r.wake_at ? `waiting until ${when(r.wake_at)}` : r.status}</span>
						</li>
					{/each}
				</ul>
				{#if activity.more}<p class="hint">And more: see <a href="/runs">Runs</a>.</p>{/if}
			{/if}
			<p class="hint">
				In the last 7 days: {Object.values(activity.runs).reduce((a, b) => a + b, 0)} started{activity.runs.failed
					? `, ${activity.runs.failed} failed`
					: ''}.
			</p>
		</section>
	{/if}
</aside>

<style>
	.sheet {
		position: absolute;
		top: 0.75rem;
		right: 0.75rem;
		bottom: 0.75rem;
		z-index: 5;
		width: min(24rem, calc(100% - 1.5rem));
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding: 0.9rem;
		border: 1px solid var(--rule);
		border-radius: 12px;
		background: var(--raised);
		box-shadow: var(--shadow-pop);
		overflow-y: auto;
	}
	.top {
		display: flex;
		justify-content: flex-end;
		margin-bottom: -2.2rem;
	}
	.close {
		width: 2rem;
		height: 2rem;
		padding: 0;
		justify-content: center;
	}
	h2 {
		font: 650 1.0625rem/1.3 var(--font-display);
		overflow-wrap: anywhere;
		padding-right: 2.5rem;
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	.live {
		display: grid;
		gap: 0.4rem;
		padding-top: 0.75rem;
		border-top: 1px solid var(--rule);
	}
	.live h3 {
		font-size: 0.9rem;
		font-weight: 700;
	}
	.live ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.35rem;
	}
	.live li {
		display: grid;
		overflow-wrap: anywhere;
	}
	dl {
		display: grid;
		gap: 0.3rem;
		margin: 0;
	}
	dl div {
		display: flex;
		gap: 0.5rem;
	}
	dt {
		color: var(--ink-2);
		min-width: 4rem;
	}
	dd {
		margin: 0;
	}
	.schedule {
		display: grid;
		gap: 0.55rem;
		margin: 0.4rem 0 0;
		padding: 0.6rem 0 0;
		border: 0;
		border-top: 1px solid var(--rule);
		min-width: 0;
	}
	.schedule legend {
		padding: 0;
		font-size: 0.85rem;
		font-weight: 700;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.875rem;
	}
</style>
