<script lang="ts" module>
	import type { CalendarRule } from '$lib/types';
	import type { RuleAction, RuleValue } from '$lib/rules';

	/** An SLA as the definition editor sends it (slas/<name>.yaml). */
	export interface SlaDefinition {
		name: string;
		label: string;
		record_type: string;
		start: string;
		pause: string;
		stop: string;
		target: RuleValue | null;
		calendar?: string;
		calendar_rules?: CalendarRule[];
		warnings?: { at: number; run: RuleAction[] }[];
		on_breach?: RuleAction[];
	}
	/** What the server says an SLA's form offers. */
	export interface SlaOptions {
		actions: string[];
		default_start: string;
		default_pause: string;
		default_stop: string;
	}
	export const blankSla = (name: string, o: SlaOptions | null): SlaDefinition => ({
		name,
		label: '',
		record_type: 'incident',
		start: o?.default_start ?? 'true',
		pause: o?.default_pause ?? '',
		stop: o?.default_stop ?? '',
		target: { literal: '8h' }
	});
</script>

<script lang="ts">
	import ActionList from '$lib/components/ActionList.svelte';
	import CalendarRulesInput from '$lib/components/CalendarRulesInput.svelte';
	import ConditionInput from '$lib/components/ConditionInput.svelte';
	import FormSection from '$lib/components/FormSection.svelte';
	import ValueInput from '$lib/components/ValueInput.svelte';
	import type { SimpleField } from '$lib/conditions';
	import { newAction, type RuleEditorInfo } from '$lib/rules';
	import type { BusinessCalendar } from '$lib/types';

	/**
	 * An SLA: which records it times, when its clock starts, pauses and stops, how long they have and in which hours,
	 * and what happens as the time runs out and when it has. Warnings and the breach are actions, as in a rule.
	 */
	let {
		value,
		readonly,
		options,
		types,
		info,
		calendars,
		groups,
		condFields
	}: {
		value: SlaDefinition;
		readonly: boolean;
		options: SlaOptions | null;
		/** The record types it may time. */
		types: { type: string; label: string }[];
		/** The app's rule editor options (GET /rules/{app}), for the actions. */
		info: RuleEditorInfo | null;
		calendars: BusinessCalendar[];
		groups: { name: string }[];
		condFields: SimpleField[];
	} = $props();

	const allowed = $derived((info?.actions ?? []).filter((a) => options?.actions.includes(a.name)));
	const isAllowed = (kind: string) => !options || options.actions.includes(kind);

	// The hours as rules; one rule counting every hour is no calendar at all.
	const hours = $derived<CalendarRule[]>(value.calendar_rules ?? (value.calendar ? [{ use: value.calendar }] : [{ use: '24x7' }]));
	function setHours(rules: CalendarRule[]) {
		const plain = rules.length === 1 && !rules[0].when;
		value.calendar = plain && rules[0].use !== '24x7' && rules[0].use !== 'group' ? rules[0].use : undefined;
		value.calendar_rules = plain ? undefined : rules;
	}

	function addWarning() {
		const at = Math.min(95, Math.max(50, ...(value.warnings ?? []).map((w) => w.at + 10)));
		const run = info && allowed.some((a) => a.name === 'notify') ? [newAction('notify', info)] : [];
		value.warnings = [...(value.warnings ?? []), { at, run }];
	}
	const removeWarning = (i: number) => (value.warnings = (value.warnings ?? []).filter((_, j) => j !== i));
</script>

<div class="form">
	<FormSection title="SLA">
		<div class="row">
			<label class="field">
				<span>Label</span>
				<input class="input" bind:value={value.label} {readonly} maxlength="60" placeholder="Resolve" />
			</label>
			<label class="field">
				<span>Times</span>
				<select class="input" bind:value={value.record_type} disabled={readonly}>
					{#if !types.some((t) => t.type === value.record_type)}<option value={value.record_type}>{value.record_type}</option>{/if}
					{#each types as t (t.type)}<option value={t.type}>{t.label}</option>{/each}
				</select>
			</label>
		</div>
	</FormSection>

	<FormSection title="Clock" hint="Checked on every save. It counts while it has started and neither pauses nor stops.">
		<ConditionInput legend="Starts" bind:expression={() => (value.start === 'true' ? '' : value.start), (v) => (value.start = v || 'true')} empty="always" fields={condFields} />
		<ConditionInput legend="Pauses" bind:expression={() => (value.pause === 'false' ? '' : value.pause), (v) => (value.pause = v || 'false')} empty="never" fields={condFields} />
		<ConditionInput legend="Stops" bind:expression={() => (value.stop === 'false' ? '' : value.stop), (v) => (value.stop = v || 'false')} empty="never" fields={condFields} />
	</FormSection>

	<FormSection title="Target" hint="Worked out again on every save, keeping the time used.">
		<ValueInput label="Time it has" bind:value={() => value.target ?? undefined, (v) => (value.target = v ?? null)} {readonly} />
		<p class="hint">A duration such as <code>4h</code>, <code>90m</code> or <code>2d</code>, or an expression giving one (<code>record.priority == 1 ? duration("4h") : duration("24h")</code>).</p>
	</FormSection>

	<FormSection title="Hours" hint="The first rule that holds for a record decides, on every save.">
		{#key value.name}
			<CalendarRulesInput rules={hours} {calendars} fields={condFields} {readonly} onchange={setHours} />
		{/key}
	</FormSection>

	{#if info}
		<FormSection title="Warnings" hint="When a share of the time is used.">
			{#each value.warnings ?? [] as w, i (i)}
				<div class="warning">
					<div class="at">
						<label>
							At
							<input class="input num" type="number" min="1" max="99" bind:value={w.at} {readonly} aria-label="Warning {i + 1}: percent used" />
							% used
						</label>
						{#if !readonly}<button type="button" class="btn quiet" aria-label="Remove warning {i + 1}" onclick={() => removeWarning(i)}>✕</button>{/if}
					</div>
					<ActionList
						bind:actions={w.run}
						{info}
						{allowed}
						{isAllowed}
						notAllowed="Not allowed in an SLA"
						recordType={value.record_type}
						{groups}
						{condFields}
						heading="Then"
						item="Warning {i + 1} action"
						empty="Nothing yet: a warning needs at least one action."
						{readonly}
					/>
				</div>
			{/each}
			{#if !readonly}<button type="button" class="btn start" onclick={addWarning}>Add a warning</button>{/if}
		</FormSection>

		<FormSection title="Breach" hint="When all of it is used.">
			<ActionList
				bind:actions={() => value.on_breach ?? [], (v) => (value.on_breach = v.length ? v : undefined)}
				{info}
				{allowed}
				{isAllowed}
				notAllowed="Not allowed in an SLA"
				recordType={value.record_type}
				{groups}
				{condFields}
				heading="Then"
				item="Breach action"
				empty="Nothing happens but the record showing it."
				{readonly}
			/>
		</FormSection>
	{/if}
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.warning {
		display: grid;
		gap: 0.5rem;
		padding: 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	.at {
		display: flex;
		align-items: center;
		justify-content: space-between;
		font-weight: 600;
	}
	.at label {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
	.num {
		width: 5rem;
	}
	.start {
		justify-self: start;
	}
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
		}
	}
</style>
