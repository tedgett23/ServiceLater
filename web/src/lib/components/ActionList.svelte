<script lang="ts">
	import type { SimpleField } from '$lib/conditions';
	import ConditionInput from '$lib/components/ConditionInput.svelte';
	import ValueInput from '$lib/components/ValueInput.svelte';
	import ScriptEditor from '$lib/builder/ScriptEditor.svelte';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { newAction, recipientLabels, type RuleAction, type RuleEditorInfo } from '$lib/rules';

	/**
	 * Actions as cards, the way a rule runs them (set a field, comment, notify, start a workflow, update linked
	 * records, a script): add, reorder, remove, each with its own condition. Shared by the rule form and the SLA form
	 * (its warnings and breach), so actions read and edit the same everywhere. `info` is the app's rule editor options
	 * (GET /rules/{app}); `allowed` what may be added here.
	 */
	let {
		actions = $bindable(),
		info,
		allowed,
		isAllowed = () => true,
		notAllowed = 'Not allowed here',
		recordType,
		groups,
		condFields,
		changes = false,
		mentions = false,
		heading = 'Actions',
		item = 'Action',
		empty = '',
		readonly = false,
		canScript = false
	}: {
		actions: RuleAction[];
		info: RuleEditorInfo;
		allowed: { name: string; label: string }[];
		/** Whether an action already there may stay (a rule's timing limits them); one that may not is marked. */
		isAllowed?: (kind: string) => boolean;
		notAllowed?: string;
		/** The record type they act on. */
		recordType: string;
		groups: { name: string }[];
		/** What the actions' conditions can test. */
		condFields: SimpleField[];
		/** Conditions may compare with the record before the save. */
		changes?: boolean;
		/** The mentioned people may be told (a rule on comments). */
		mentions?: boolean;
		heading?: string;
		/** What each card is called to assistive technology ("Action 2: Notify"). */
		item?: string;
		/** Said when there are none. */
		empty?: string;
		readonly?: boolean;
		/** Script actions are changed only with scripts:edit. */
		canScript?: boolean;
	} = $props();

	const uid = $props.id();
	let adding = $state('');
	const actionLabel = (kind: string) => info.actions.find((a) => a.name === kind)?.label ?? kind;
	const typeLabel = (t: string) => (t === 'task' ? 'Every record type' : lifecycle.typeLabel(t));

	const humanize = (s: string) => (s.charAt(0).toUpperCase() + s.slice(1)).replaceAll('_', ' ').replace(/ id$/, '');

	/** What set and record.update may change on a type's records: the record's own fields and its form's. */
	type Settable = { field: string; label: string; kind: 'text' | 'textarea' | 'number' | 'boolean' | 'choice'; options?: { value: string; label: string }[] };
	function settableFor(type: string): Settable[] {
		const out: Settable[] = [];
		for (const s of info.settable) {
			if (s.only && s.only !== type) continue;
			if (s.field === 'priority') {
				out.push({ field: s.field, label: 'Priority', kind: 'choice', options: ['1', '2', '3', '4'].map((v) => ({ value: v, label: v })) });
			} else if (s.field === 'assignment_group') {
				out.push({ field: s.field, label: 'Assignment group', kind: 'choice', options: groups.map((g) => ({ value: g.name, label: g.name })) });
			} else if (s.values) {
				out.push({ field: s.field, label: humanize(s.field), kind: 'choice', options: s.values.map((v) => ({ value: v, label: v || '(none)' })) });
			} else {
				out.push({ field: s.field, label: s.field === 'assignee_id' ? 'Assignee (a user id)' : humanize(s.field), kind: s.type === 'number' ? 'number' : s.field === 'description' ? 'textarea' : 'text' });
			}
		}
		for (const f of forms.of(type)?.fields ?? []) {
			if (f.core) continue;
			const kind = f.type === 'choice' ? 'choice' : f.type === 'boolean' ? 'boolean' : f.type === 'number' ? 'number' : f.type === 'textarea' ? 'textarea' : 'text';
			out.push({ field: `fields.${f.name}`, label: `${f.label} (form)`, kind, options: f.options });
		}
		return out;
	}
	const settable = $derived(settableFor(recordType));
	const settableOf = (field?: string) => settable.find((s) => s.field === field);

	// Priority is a whole number even though the form shows it as a choice.
	function setValueFor(field: string | undefined): Settable['kind'] {
		return field === 'priority' ? 'number' : (settableOf(field)?.kind ?? 'text');
	}

	function add() {
		if (!adding) return;
		actions = [...actions, newAction(adding, info)];
		adding = '';
	}
	function move(i: number, by: -1 | 1) {
		const run = [...actions];
		[run[i], run[i + by]] = [run[i + by], run[i]];
		actions = run;
	}
	const remove = (i: number) => (actions = actions.filter((_, j) => j !== i));

	function toggleRecipient(a: RuleAction, who: string, on: boolean) {
		const rest = (a.to ?? []).filter((t) => t !== who);
		a.to = on ? [...rest.filter((t) => !t.startsWith('=')), who, ...rest.filter((t) => t.startsWith('='))] : rest;
	}
	const exprRecipients = (a: RuleAction) => (a.to ?? []).map((t, i) => ({ t, i })).filter((x) => x.t.startsWith('='));

	const linkedFrom = $derived(info.linked.filter((l) => l.from === recordType));
	const linkedType = (name?: string) => info.linked.find((l) => l.name === name)?.type ?? '';
	const statesOf = (type: string) => lifecycle.byType[type]?.states ?? [];

	function addSet(a: RuleAction) {
		const used = Object.keys(a.set ?? {});
		const next = settableFor(linkedType(a.linked)).find((s) => !used.includes(s.field) && !s.field.startsWith('fields.'));
		if (next) a.set = { ...(a.set ?? {}), [next.field]: next.kind === 'number' ? { literal: 0 } : { literal: '' } };
	}
	function renameSet(a: RuleAction, from: string, to: string) {
		const entries = Object.entries(a.set ?? {}).map(([k, v]) => (k === from ? [to, v] : [k, v]));
		a.set = Object.fromEntries(entries);
	}
	function dropSet(a: RuleAction, field: string) {
		const { [field]: _, ...rest } = a.set ?? {};
		a.set = Object.keys(rest).length ? rest : undefined;
	}
</script>

<section class="actions" aria-labelledby="{uid}-h">
	<h3 id="{uid}-h">{heading}</h3>
	{#if actions.length === 0 && empty}<p class="hint">{empty}</p>{/if}
	<ol>
		{#each actions as a, i (i)}
			{@const ok = isAllowed(a.action)}
			<li class="card" aria-label="{item} {i + 1}: {actionLabel(a.action)}">
				<div class="card-head">
					<span class="kind">{actionLabel(a.action)}</span>
					{#if !ok}<span class="warn">{notAllowed}</span>{/if}
					{#if !readonly}
						<span class="tools">
							<button type="button" class="btn quiet" aria-label="Move action {i + 1} up" disabled={i === 0} onclick={() => move(i, -1)}>↑</button>
							<button type="button" class="btn quiet" aria-label="Move action {i + 1} down" disabled={i === actions.length - 1} onclick={() => move(i, 1)}>↓</button>
							<button type="button" class="btn quiet" aria-label="Remove action {i + 1}" onclick={() => remove(i)}>✕</button>
						</span>
					{/if}
				</div>

				{#if a.action === 'set' || a.action === 'record.update'}
					<label class="field">
						<span>Field</span>
						<select class="input" aria-label="Field to set" value={a.field ?? ''} disabled={readonly} onchange={(e) => {
							a.field = e.currentTarget.value;
							a.value = setValueFor(a.field) === 'number' ? { literal: a.field === 'priority' ? 2 : 0 } : { literal: settableOf(a.field)?.options?.[0]?.value ?? '' };
						}}>
							{#if a.field && !settableOf(a.field)}<option value={a.field}>{a.field}</option>{/if}
							{#each settable as s (s.field)}<option value={s.field}>{s.label}</option>{/each}
						</select>
					</label>
					{@const s = settableOf(a.field)}
					<ValueInput label="To" bind:value={a.value} kind={a.field === 'priority' ? 'number' : (s?.kind ?? 'text')} options={s?.options} {readonly} />
				{:else if a.action === 'abort'}
					<ValueInput label="Message the person sees" bind:value={a.message} {readonly} />
				{:else if a.action === 'comment.add'}
					<ValueInput label="Comment" bind:value={a.body} kind="textarea" {readonly} />
					<label class="check"><input type="checkbox" bind:checked={() => !!a.internal, (v) => (a.internal = v || undefined)} disabled={readonly} /> Internal note</label>
				{:else if a.action === 'notify'}
					<label class="field">
						<span>Message</span>
						<select class="input" aria-label="Notification template" bind:value={a.template} disabled={readonly}>
							{#if a.template && !info.templates.some((t) => t.name === a.template)}<option value={a.template}>{a.template}</option>{/if}
							{#each info.templates as t (t.name)}<option value={t.name}>{t.name}</option>{/each}
						</select>
						{#if info.templates.find((t) => t.name === a.template)?.title}
							<small class="hint">Its title: <code>{info.templates.find((t) => t.name === a.template)?.title}</code></small>
						{/if}
					</label>
					<fieldset class="who">
						<legend>Tell</legend>
						<div class="checks">
							{#each info.recipients as r (r)}
								{#if r !== 'mentioned' || mentions}
									<label class="check">
										<input type="checkbox" checked={(a.to ?? []).includes(r)} disabled={readonly} onchange={(e) => toggleRecipient(a, r, e.currentTarget.checked)} />
										{recipientLabels[r] ?? r}
									</label>
								{/if}
							{/each}
						</div>
						{#each exprRecipients(a) as x (x.i)}
							<div class="expr-row">
								<input
									class="input mono"
									aria-label="People from an expression {x.i + 1}"
									value={x.t.slice(1)}
									{readonly}
									oninput={(e) => (a.to = (a.to ?? []).map((t, j) => (j === x.i ? '=' + e.currentTarget.value : t)))}
								/>
								{#if !readonly}<button type="button" class="btn quiet" aria-label="Remove expression {x.i + 1}" onclick={() => (a.to = (a.to ?? []).filter((_, j) => j !== x.i))}>✕</button>{/if}
							</div>
						{/each}
						{#if !readonly}
							<button type="button" class="link" onclick={() => (a.to = [...(a.to ?? []), '=[record.requester_manager_id]'])}>+ people from an expression</button>
						{/if}
						<p class="hint">Nobody is told about their own change, and only people who can see the record are told.</p>
					</fieldset>
				{:else if a.action === 'workflow.start'}
					<label class="field">
						<span>Workflow</span>
						<select class="input" aria-label="Workflow to start" bind:value={a.workflow} disabled={readonly}>
							{#if a.workflow && !info.workflows.includes(a.workflow)}<option value={a.workflow}>{a.workflow}</option>{/if}
							{#each info.workflows as w (w)}<option value={w}>{w}</option>{/each}
						</select>
						{#if info.workflows.length === 0}<small class="hint">{info.app} has no workflows yet.</small>{/if}
					</label>
				{:else if a.action === 'linked.update'}
					<label class="field">
						<span>Records</span>
						<select class="input" aria-label="Linked records" bind:value={a.linked} disabled={readonly}>
							{#if a.linked && !linkedFrom.some((l) => l.name === a.linked)}<option value={a.linked}>{a.linked}</option>{/if}
							{#each linkedFrom as l (l.name)}<option value={l.name}>Linked {l.name} ({lifecycle.typeLabel(l.type)})</option>{/each}
						</select>
						{#if linkedFrom.length === 0}<small class="hint">Nothing is linked to {typeLabel(recordType).toLowerCase()} records this way.</small>{/if}
					</label>
					<label class="field">
						<span>Move each to</span>
						<select class="input" aria-label="Status for linked records" value={a.status ?? ''} disabled={readonly} onchange={(e) => (a.status = e.currentTarget.value || undefined)}>
							<option value="">Leave the status</option>
							{#if a.status && !statesOf(linkedType(a.linked)).some((s) => s.id === a.status)}<option value={a.status}>{a.status}</option>{/if}
							{#each statesOf(linkedType(a.linked)) as s (s.id)}<option value={s.id}>{s.label}</option>{/each}
						</select>
					</label>
					{#each Object.entries(a.set ?? {}) as [field, v] (field)}
						{@const linkedFields = settableFor(linkedType(a.linked)).filter((s) => !s.field.startsWith('fields.'))}
						<div class="set-row">
							<select class="input" aria-label="Field to set on linked records" value={field} disabled={readonly} onchange={(e) => renameSet(a, field, e.currentTarget.value)}>
								{#if !linkedFields.some((s) => s.field === field)}<option value={field}>{field}</option>{/if}
								{#each linkedFields as s (s.field)}<option value={s.field}>{s.label}</option>{/each}
							</select>
							<ValueInput label="Set {field} to" bind:value={() => v, (nv) => (a.set = { ...(a.set ?? {}), [field]: nv ?? { literal: '' } })} kind={setValueFor(field) === 'number' ? 'number' : settableOf(field)?.kind === 'textarea' ? 'textarea' : 'text'} {readonly} />
							{#if !readonly}<button type="button" class="btn quiet" aria-label="Stop setting {field}" onclick={() => dropSet(a, field)}>✕</button>{/if}
						</div>
					{/each}
					{#if !readonly}<button type="button" class="link" onclick={() => addSet(a)}>+ set a field on each</button>{/if}
					<label class="check">
						<input type="checkbox" checked={!!a.body} disabled={readonly} onchange={(e) => (a.body = e.currentTarget.checked ? { literal: '' } : undefined)} />
						Comment on each
					</label>
					{#if a.body}<ValueInput label="Comment on each" bind:value={a.body} kind="textarea" {readonly} />{/if}
				{:else if a.action === 'script'}
					<ScriptEditor value={a.script ?? ''} readonly={readonly || !canScript} label="Script of action {i + 1}" app={info.app} onchange={(t) => (a.script = t)} />
					{#if !canScript}<p class="hint">Changing a script needs the scripts:edit permission.</p>{/if}
				{:else}
					<p class="hint">This action is shown in the YAML tab.</p>
				{/if}

				<ConditionInput legend="Only" bind:expression={() => a.when ?? '', (v) => (a.when = v || undefined)} empty="always" fields={condFields} {changes} />
			</li>
		{/each}
	</ol>
	{#if !readonly}
		<div class="add">
			<select class="input" aria-label="Action to add" bind:value={adding}>
				<option value="">Add an action…</option>
				{#each allowed as x (x.name)}<option value={x.name}>{x.label}</option>{/each}
			</select>
			<button type="button" class="btn" disabled={!adding} onclick={add}>Add</button>
		</div>
	{/if}
</section>

<style>
	.field {
		display: grid;
		gap: 0.3rem;
		min-width: 0;
	}
	.field > span {
		font-size: 0.875rem;
		font-weight: 600;
	}
	.mono {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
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
	h3 {
		font: 650 1rem/1.3 var(--font-display);
		margin: 0 0 0.5rem;
	}
	ol {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.75rem;
	}
	.card {
		display: grid;
		gap: 0.7rem;
		padding: 0.75rem 0.85rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		min-width: 0;
	}
	.card-head {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.kind {
		font-weight: 650;
	}
	.warn {
		font-size: 0.8125rem;
		color: var(--red);
		font-weight: 600;
	}
	.tools {
		margin-left: auto;
		display: flex;
		gap: 0.15rem;
	}
	.who {
		margin: 0;
		padding: 0;
		border: 0;
		display: grid;
		gap: 0.4rem;
		min-width: 0;
	}
	.who legend {
		float: left;
		padding: 0;
		font-size: 0.875rem;
		font-weight: 600;
	}
	.expr-row,
	.set-row {
		display: flex;
		gap: 0.4rem;
		align-items: start;
		flex-wrap: wrap;
	}
	.expr-row .input {
		flex: 1;
		min-width: 12rem;
	}
	.set-row > :global(.value) {
		flex: 1;
		min-width: 12rem;
	}
	.link {
		justify-self: start;
		background: none;
		border: 0;
		padding: 0;
		color: var(--blue);
		font-weight: 600;
		font-size: 0.875rem;
		cursor: pointer;
	}
	.add {
		display: flex;
		gap: 0.5rem;
		margin-top: 0.75rem;
	}
</style>
