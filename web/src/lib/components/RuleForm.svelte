<script lang="ts">
	import type { SimpleField } from '$lib/conditions';
	import ConditionInput from '$lib/components/ConditionInput.svelte';
	import ActionList from '$lib/components/ActionList.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { actionsAt, allowedAt, events, timings, type Rule, type RuleEditorInfo } from '$lib/rules';

	/**
	 * A rule as a form (Admin → Rules): which records, when, on what condition, and its actions as cards. Everything the
	 * form cannot draw (lookups) is kept as it is, and the YAML tab shows it. The server checks the whole rule.
	 */
	let {
		rule = $bindable(),
		info,
		groups,
		condFields,
		readonly = false,
		canScript = false
	}: {
		rule: Rule;
		info: RuleEditorInfo;
		groups: { name: string }[];
		/** What the rule's and its actions' simple conditions can test. */
		condFields: SimpleField[];
		readonly?: boolean;
		/** Script actions are changed only with scripts:edit. */
		canScript?: boolean;
	} = $props();

	const allowed = $derived(actionsAt(info, rule.timing));
	const typeLabel = (t: string) => (t === 'task' ? 'Every record type' : lifecycle.typeLabel(t));

	function setTiming(t: Rule['timing']) {
		if (readonly || t === rule.timing) return;
		rule.timing = t;
		if (t !== 'after') rule.on = rule.on.filter((e) => e !== 'comment');
		if (rule.on.length === 0) rule.on = ['create'];
		if (t !== 'after') rule.run_as = undefined;
		if (t === 'async' && rule.on_error === 'skip') rule.on_error = 'block';
	}

	function toggleEvent(id: string, on: boolean) {
		rule.on = on ? [...rule.on.filter((e) => e !== id), id].sort((a, b) => events.findIndex((x) => x.id === a) - events.findIndex((x) => x.id === b)) : rule.on.filter((e) => e !== id);
	}

</script>

<div class="form">
	<fieldset class="row">
		<legend>Runs on</legend>
		<select class="input" aria-label="Record type" bind:value={rule.record_type} disabled={readonly}>
			{#each info.record_types as t (t)}<option value={t}>{typeLabel(t)}</option>{/each}
		</select>
	</fieldset>

	<fieldset class="row">
		<legend>Timing</legend>
		<div>
			<div class="segmented" role="group" aria-label="Timing">
				{#each timings as t (t.id)}
					<button type="button" aria-pressed={rule.timing === t.id} disabled={readonly} onclick={() => setTiming(t.id)}>{t.label}</button>
				{/each}
			</div>
			<p class="hint">{timings.find((t) => t.id === rule.timing)?.help}</p>
		</div>
	</fieldset>

	<fieldset class="row">
		<legend>When a record is</legend>
		<div class="checks">
			{#each events as e (e.id)}
				{#if e.id !== 'comment' || rule.timing === 'after'}
					<label class="check">
						<input type="checkbox" checked={rule.on.includes(e.id)} disabled={readonly} onchange={(ev) => toggleEvent(e.id, ev.currentTarget.checked)} />
						{e.label}
					</label>
				{/if}
			{/each}
		</div>
	</fieldset>

	<ConditionInput
		legend="Runs"
		bind:expression={() => rule.when ?? '', (v) => (rule.when = v || undefined)}
		empty="always"
		fields={condFields}
		changes
		placeholder={'has(record.assignment_group_id) && !has(record.assignee_id)'}
	/>

	<div class="pair">
		{#if rule.timing !== 'async'}
			<label class="field">
				<span>If the rule cannot be worked out</span>
				<select class="input" bind:value={rule.on_error} disabled={readonly}>
					<option value="block">Refuse the save</option>
					<option value="skip">Skip the rule</option>
				</select>
			</label>
		{/if}
		<label class="field">
			<span>Order</span>
			<input class="input num" type="number" min="0" max="1000" step="1" bind:value={rule.order} disabled={readonly} />
			<small class="hint">Lower runs first (100 unless set).</small>
		</label>
		{#if rule.timing === 'after'}
			<label class="check">
				<input type="checkbox" checked={rule.run_as === 'app'} disabled={readonly} onchange={(e) => (rule.run_as = e.currentTarget.checked ? 'app' : undefined)} />
				Act as the app (with its permissions), not as the person saving
			</label>
		{/if}
	</div>

	{#if rule.lookups && Object.keys(rule.lookups).length}
		<p class="note">
			This rule counts records first ({Object.keys(rule.lookups).join(', ')}), read as <code>lookups.name</code>. Change what it
			counts in the YAML tab; the form keeps it as it is.
		</p>
	{/if}

	<ActionList
		bind:actions={rule.run}
		{info}
		allowed={allowed}
		isAllowed={(kind) => allowedAt(info, kind, rule.timing)}
		notAllowed="Not allowed {timings.find((t) => t.id === rule.timing)?.label.toLowerCase()}"
		recordType={rule.record_type}
		{groups}
		{condFields}
		changes={rule.timing !== 'async'}
		mentions={rule.on.includes('comment')}
		empty="Nothing yet: a rule needs at least one action."
		{readonly}
		{canScript}
	/>
</div>

<style>
	.form {
		display: grid;
		gap: 1rem;
	}
	.row {
		display: grid;
		grid-template-columns: 9rem 1fr;
		align-items: start;
		gap: 0.75rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.row legend {
		float: left;
		padding: 0.4rem 0 0;
		font-weight: 600;
		font-size: 0.875rem;
	}
	.pair {
		display: flex;
		flex-wrap: wrap;
		gap: 1rem 1.5rem;
		align-items: start;
	}
	.field {
		display: grid;
		gap: 0.3rem;
		min-width: 0;
	}
	.field > span {
		font-size: 0.875rem;
		font-weight: 600;
	}
	.input {
		min-height: 2.1rem;
		padding: 0.35rem 0.55rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
		font: inherit;
		max-width: 100%;
	}
	.num {
		width: 6rem;
	}
	.checks {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem 1.1rem;
		padding-top: 0.35rem;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.9rem;
	}
	.hint {
		margin: 0.3rem 0 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.note {
		margin: 0;
		padding: 0.6rem 0.75rem;
		border-radius: var(--radius);
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.875rem;
	}
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
			gap: 0.3rem;
		}
	}
</style>
