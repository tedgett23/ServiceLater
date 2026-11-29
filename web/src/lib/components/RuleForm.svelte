<script lang="ts">
	import type { SimpleField } from '$lib/conditions';
	import ConditionInput from '$lib/components/ConditionInput.svelte';
	import ValueInput from '$lib/components/ValueInput.svelte';
	import ScriptEditor from '$lib/builder/ScriptEditor.svelte';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { actionsAt, allowedAt, events, newAction, recipientLabels, timings, type Rule, type RuleAction, type RuleEditorInfo } from '$lib/rules';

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

	let adding = $state('');
	const allowed = $derived(actionsAt(info, rule.timing));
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
	const settable = $derived(settableFor(rule.record_type));
	const settableOf = (field?: string) => settable.find((s) => s.field === field);

	// Priority is a whole number even though the form shows it as a choice.
	function setValueFor(field: string | undefined): Settable['kind'] {
		return field === 'priority' ? 'number' : (settableOf(field)?.kind ?? 'text');
	}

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

	function add() {
		if (!adding) return;
		rule.run = [...rule.run, newAction(adding, info)];
		adding = '';
	}
	function move(i: number, by: -1 | 1) {
		const run = [...rule.run];
		[run[i], run[i + by]] = [run[i + by], run[i]];
		rule.run = run;
	}
	const remove = (i: number) => (rule.run = rule.run.filter((_, j) => j !== i));

	function toggleRecipient(a: RuleAction, who: string, on: boolean) {
		const rest = (a.to ?? []).filter((t) => t !== who);
		a.to = on ? [...rest.filter((t) => !t.startsWith('=')), who, ...rest.filter((t) => t.startsWith('='))] : rest;
	}
	const exprRecipients = (a: RuleAction) => (a.to ?? []).map((t, i) => ({ t, i })).filter((x) => x.t.startsWith('='));

	const linkedFrom = $derived(info.linked.filter((l) => l.from === rule.record_type));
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

	<section class="actions" aria-labelledby="actions-h">
		<h3 id="actions-h">Actions</h3>
		{#if rule.run.length === 0}<p class="hint">Nothing yet: a rule needs at least one action.</p>{/if}
		<ol>
			{#each rule.run as a, i (i)}
				{@const ok = allowedAt(info, a.action, rule.timing)}
				<li class="card" aria-label="Action {i + 1}: {actionLabel(a.action)}">
					<div class="card-head">
						<span class="kind">{actionLabel(a.action)}</span>
						{#if !ok}<span class="warn">Not allowed {timings.find((t) => t.id === rule.timing)?.label.toLowerCase()}</span>{/if}
						{#if !readonly}
							<span class="tools">
								<button type="button" class="btn quiet" aria-label="Move action {i + 1} up" disabled={i === 0} onclick={() => move(i, -1)}>↑</button>
								<button type="button" class="btn quiet" aria-label="Move action {i + 1} down" disabled={i === rule.run.length - 1} onclick={() => move(i, 1)}>↓</button>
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
									{#if r !== 'mentioned' || rule.on.includes('comment')}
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
							{#if linkedFrom.length === 0}<small class="hint">Nothing is linked to {typeLabel(rule.record_type).toLowerCase()} records this way.</small>{/if}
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

					<ConditionInput legend="Only" bind:expression={() => a.when ?? '', (v) => (a.when = v || undefined)} empty="always" fields={condFields} changes={rule.timing !== 'async'} />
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
	.note {
		margin: 0;
		padding: 0.6rem 0.75rem;
		border-radius: var(--radius);
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.875rem;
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
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
			gap: 0.3rem;
		}
	}
</style>
