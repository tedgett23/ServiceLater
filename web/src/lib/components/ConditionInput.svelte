<script lang="ts">
	import { untrack } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import {
		defaultValue,
		isGroup,
		needs,
		newRow,
		opLabels,
		opsFor,
		parse,
		rowExpression,
		rowsOf,
		summary,
		toExpression,
		type Context,
		type Group,
		type Op,
		type Row,
		type SimpleField
	} from '$lib/conditions';

	/**
	 * When something applies: always or never, built from rows in groups (all or any of them, one level of groups inside),
	 * or a CEL expression for anything more. A built condition is kept as the expression it stands for, said in words
	 * underneath, and can be tried on a record. An expression the builder can show opens in the builder; any other
	 * stays an expression, never rewritten.
	 */
	let {
		legend,
		expression = $bindable(''),
		always = $bindable(false),
		empty,
		offersAlways = false,
		fields,
		placeholder = '',
		changes = false,
		testable = true
	}: {
		/** Shown, Required, Read-only, Runs. The expression's box is "<legend> when". */
		legend: string;
		expression?: string;
		/** Set for "Always" (required: true); only when offersAlways. */
		always?: boolean;
		/** What no condition means: always (shown, runs), or never (required, read-only). */
		empty: 'always' | 'never';
		/** Offer both Never and Always (required). */
		offersAlways?: boolean;
		fields: SimpleField[];
		placeholder?: string;
		/** A rule's condition: it may ask what changed in the save. */
		changes?: boolean;
		/** Offer trying it on a record (the editors' people may). */
		testable?: boolean;
	} = $props();

	type Mode = 'always' | 'never' | 'simple' | 'expression';
	const modes = $derived<Mode[]>(offersAlways ? ['never', 'always', 'simple', 'expression'] : [empty, 'simple', 'expression']);
	const modeLabel: Record<Mode, string> = { always: 'Always', never: 'Never', simple: 'Simple', expression: 'Expression' };
	const ctx = $derived<Context>({ changes });

	const start = untrack(() => {
		if (always) return { mode: 'always' as Mode, group: blank() };
		if (!expression.trim()) return { mode: empty as Mode, group: blank() };
		const g = parse(expression, fields, { changes });
		return g ? { mode: 'simple' as Mode, group: g } : { mode: 'expression' as Mode, group: blank() };
	});
	let mode = $state<Mode>(start.mode);
	let group = $state<Group>(start.group);
	/** The expression could not be shown in the builder when Simple was asked for. */
	let unreadable = $state(false);

	function blank(): Group {
		return { match: 'all', items: [] };
	}

	function choose(m: Mode) {
		if (m === mode) return;
		unreadable = false;
		if (m === 'always' || m === 'never') {
			always = m === 'always' && offersAlways;
			expression = '';
		} else {
			always = false;
		}
		if (m === 'simple') {
			if (expression.trim()) {
				const g = parse(expression, fields, ctx);
				if (!g) {
					unreadable = true;
					return;
				}
				group = g;
			} else {
				group = { match: 'all', items: fields.length ? [newRow(fields[0], ctx)] : [] };
				changed();
			}
		}
		mode = m;
	}

	function startOver() {
		unreadable = false;
		group = { match: 'all', items: fields.length ? [newRow(fields[0], ctx)] : [] };
		mode = 'simple';
		changed();
	}

	function changed() {
		expression = toExpression(group, fields);
		tried = null;
	}

	const fieldOf = (r: Row) => fields.find((f) => f.name === r.field);
	const allRows = $derived(rowsOf(group));
	const number = (r: Row) => allRows.indexOf(r) + 1;

	function setField(r: Row, name: string) {
		const f = fields.find((x) => x.name === name)!;
		r.field = name;
		const ops = opsFor(f, ctx);
		if (!ops.includes(r.op)) r.op = ops[0];
		r.value = undefined;
		r.values = undefined;
		Object.assign(r, defaultValue(f, r.op));
		changed();
	}
	function setOp(r: Row, op: Op) {
		const f = fieldOf(r)!;
		const before = needs(r.op);
		r.op = op;
		if (needs(op) !== before) {
			r.value = undefined;
			r.values = undefined;
			Object.assign(r, defaultValue(f, op));
		}
		changed();
	}
	function setValue(r: Row, raw: string) {
		const f = fieldOf(r)!;
		const kind = needs(r.op);
		r.value = kind === 'days' || f.type === 'number' || f.type === 'priority' ? Math.trunc(Number(raw) || 0) : f.type === 'boolean' ? raw === 'true' : raw;
		changed();
	}
	function addValue(r: Row, raw: string) {
		if (!raw) return;
		const f = fieldOf(r)!;
		const v = f.type === 'priority' ? Number(raw) : raw;
		if (!(r.values ?? []).some((x) => String(x) === raw)) r.values = [...(r.values ?? []), v];
		changed();
	}
	function dropValue(r: Row, v: string | number) {
		r.values = (r.values ?? []).filter((x) => x !== v);
		changed();
	}
	function addRow(g: Group) {
		if (fields.length) g.items.push(newRow(fields[0], ctx));
		changed();
	}
	function addGroup() {
		if (fields.length) group.items.push({ match: group.match === 'all' ? 'any' : 'all', items: [newRow(fields[0], ctx)] });
		changed();
	}
	function remove(g: Group, i: number) {
		g.items.splice(i, 1);
		if (g !== group && g.items.length === 0) group.items = group.items.filter((x) => x !== g);
		changed();
	}
	const optionLabel = (f: SimpleField, v: string | number) => f.options?.find((o) => o.value === String(v))?.label ?? String(v);

	const said = $derived(mode === 'simple' && group.items.length ? summary(group, fields) : '');

	// Trying it on a record: the whole condition and each row, worked out by the server as a save would.
	let tryRef = $state('');
	let trying = $state(false);
	type Result = { value?: boolean; error?: string };
	let tried = $state<{ reference: string; title: string; whole: Result; rows: Map<Row, Result> } | null>(null);
	let tryError = $state('');

	async function tryIt() {
		const ref = tryRef.trim();
		if (!ref || !expression.trim()) return;
		trying = true;
		tryError = '';
		const rows = mode === 'simple' ? allRows : [];
		try {
			const r = await api<{ reference: string; title: string; results: Result[] }>('/api/v1/conditions/test', {
				method: 'POST',
				body: { record: ref, expressions: [expression, ...rows.map((x) => rowExpression(x, fields))] }
			});
			tried = { reference: r.reference, title: r.title, whole: r.results[0], rows: new Map(rows.map((x, i) => [x, r.results[i + 1]])) };
		} catch (err) {
			tried = null;
			tryError = err instanceof ApiError && err.status === 404 ? `There is no record ${ref} you can see.` : err instanceof Error ? err.message : 'That did not work';
		} finally {
			trying = false;
		}
	}
	const mark = (r: Result | undefined) => (r?.error ? '!' : r?.value ? '✓' : '✗');
	const markLabel = (r: Result | undefined) => (r?.error ? `could not be worked out: ${r.error}` : r?.value ? 'holds' : 'does not hold');
</script>

{#snippet rowView(r: Row, g: Group, i: number)}
	{@const f = fieldOf(r)}
	{@const n = number(r)}
	{@const res = tried?.rows.get(r)}
	<div class="row">
		<span class="word">{i === 0 ? '' : g.match === 'all' ? 'and' : 'or'}</span>
		<select class="select" aria-label="{legend}: field {n}" value={r.field} onchange={(e) => setField(r, e.currentTarget.value)}>
			{#if !f}<option value={r.field}>{r.field}</option>{/if}
			{#each fields as x (x.name)}<option value={x.name}>{x.label}</option>{/each}
		</select>
		<select class="select" aria-label="{legend}: test {n}" value={r.op} onchange={(e) => setOp(r, e.currentTarget.value as Op)}>
			{#each f ? opsFor(f, ctx) : [r.op] as op (op)}<option value={op}>{opLabels[op]}</option>{/each}
		</select>
		{#if f}
			{@const kind = needs(r.op)}
			{#if kind === 'many'}
				<span class="chips">
					{#each r.values ?? [] as v (v)}
						<span class="chip">{optionLabel(f, v)}<button type="button" class="x" aria-label="Remove {optionLabel(f, v)} from condition {n}" onclick={() => dropValue(r, v)}>×</button></span>
					{/each}
					<select class="select add" aria-label="{legend}: add a value to {n}" value="" onchange={(e) => {
						addValue(r, e.currentTarget.value);
						e.currentTarget.value = '';
					}}>
						<option value="">+ value</option>
						{#each (f.options ?? []).filter((o) => !(r.values ?? []).some((v) => String(v) === o.value)) as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
					</select>
				</span>
			{:else if kind === 'days'}
				<span class="days">
					<input class="select num" type="number" min="0" step="1" aria-label="{legend}: value {n}" value={Number(r.value ?? 0)} oninput={(e) => setValue(r, e.currentTarget.value)} />
					<span class="word">{r.op === 'older_than' ? 'days ago' : 'days'}</span>
				</span>
			{:else if kind === 'date'}
				<input class="select" type="date" aria-label="{legend}: value {n}" value={String(r.value ?? '')} oninput={(e) => setValue(r, e.currentTarget.value)} />
			{:else if kind === 'one'}
				{#if f.options && r.op !== 'has_class'}
					<select class="select" aria-label="{legend}: value {n}" value={String(r.value ?? '')} onchange={(e) => setValue(r, e.currentTarget.value)}>
						{#each f.options as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
					</select>
				{:else if f.type === 'boolean'}
					<select class="select" aria-label="{legend}: value {n}" value={String(r.value === true)} onchange={(e) => setValue(r, e.currentTarget.value)}>
						<option value="true">Yes</option>
						<option value="false">No</option>
					</select>
				{:else}
					<input
						class="select"
						aria-label="{legend}: value {n}"
						type={f.type === 'number' ? 'number' : 'text'}
						placeholder={r.op === 'has_class' ? 'server' : ''}
						value={r.value ?? ''}
						oninput={(e) => setValue(r, e.currentTarget.value)}
					/>
				{/if}
			{/if}
		{/if}
		{#if res}<span class="mark" class:yes={res.value && !res.error} class:no={!res.value || res.error} title={markLabel(res)} aria-label="Condition {n} {markLabel(res)}">{mark(res)}</span>{/if}
		<button type="button" class="btn quiet x-row" aria-label="Remove condition {n}" onclick={() => remove(g, i)}>×</button>
	</div>
{/snippet}

{#snippet groupView(g: Group, depth: number)}
	<div class="group" class:nested={depth > 0}>
		<div class="match">
			<span class="word">{depth === 0 ? 'when' : ''}</span>
			<select class="select" aria-label={depth === 0 ? `${legend}: match` : `${legend}: inner group match`} value={g.match} onchange={(e) => {
				g.match = e.currentTarget.value as Group['match'];
				changed();
			}}>
				<option value="all">all</option>
				<option value="any">any</option>
			</select>
			<span class="word">of these {depth === 0 ? 'are true' : ''}</span>
			{#if depth > 0}
				<button type="button" class="btn quiet x-row" aria-label="Remove this group" onclick={() => remove(group, group.items.indexOf(g))}>×</button>
			{/if}
		</div>
		{#each g.items as item, i (item)}
			{#if isGroup(item)}
				{@render groupView(item, depth + 1)}
			{:else}
				{@render rowView(item, g, i)}
			{/if}
		{/each}
		{#if fields.length}
			<div class="adds">
				<button type="button" class="link" onclick={() => addRow(g)}>+ condition</button>
				{#if depth === 0}<button type="button" class="link" onclick={addGroup}>+ group</button>{/if}
			</div>
		{/if}
	</div>
{/snippet}

<fieldset class="cond" aria-label={legend}>
	<div class="head">
		<legend>{legend}</legend>
		<div class="segmented" role="group" aria-label="{legend}: how">
			{#each modes as m (m)}
				<button type="button" aria-pressed={mode === m} onclick={() => choose(m)}>{modeLabel[m]}</button>
			{/each}
		</div>
	</div>
	{#if unreadable}
		<p class="help" role="status">
			This expression is more than the builder can show, so it stays an expression.
			<button type="button" class="link" onclick={startOver}>Start over in the builder</button>
		</p>
	{/if}
	{#if mode === 'simple'}
		{#if fields.length === 0}
			<p class="help">There are no fields to build a condition from yet: add a field, or write an expression.</p>
		{:else}
			{@render groupView(group, 0)}
			{#if said}<p class="say">{legend} when {said}.</p>{/if}
			<details class="as-cel">
				<summary>As an expression</summary>
				<code class="cel">{expression}</code>
			</details>
		{/if}
	{:else if mode === 'expression'}
		<label class="field">
			<span class="sr-only">{legend} when</span>
			<input aria-label="{legend} when" class="mono" bind:value={expression} {placeholder} spellcheck="false" autocomplete="off" oninput={() => (tried = null)} />
		</label>
	{/if}
	{#if testable && (mode === 'simple' || mode === 'expression') && expression.trim()}
		<!-- Not a form: this often sits inside one (the form editor), and Enter here must not save that. -->
		<div class="try" role="group" aria-label="{legend}: try on a record">
			<input
				class="select ref"
				aria-label="{legend}: record to try"
				placeholder="INC42"
				bind:value={tryRef}
				autocomplete="off"
				onkeydown={(e) => {
					if (e.key === 'Enter') {
						e.preventDefault();
						void tryIt();
					}
				}}
			/>
			<button type="button" class="btn" disabled={trying || !tryRef.trim()} onclick={tryIt}>{trying ? 'Trying…' : 'Try it'}</button>
			{#if tried}
				<span class="result" role="status">
					<strong class:yes={tried.whole.value && !tried.whole.error} class:no={!tried.whole.value || tried.whole.error}>
						{tried.whole.error ? 'Could not be worked out' : tried.whole.value ? 'Holds' : 'Does not hold'}
					</strong>
					for {tried.reference} {tried.title}{#if tried.whole.error}: {tried.whole.error}{/if}
				</span>
			{:else if tryError}
				<span class="result bad" role="alert">{tryError}</span>
			{/if}
		</div>
		{#if tried && changes}<p class="help">Tried as a save that changes nothing: a test of what changed does not hold.</p>{/if}
	{/if}
</fieldset>

<style>
	.cond {
		container-type: inline-size;
		border: 1px solid var(--rule);
		border-radius: 8px;
		padding: 0.6rem 0.75rem;
		background: var(--ground);
		display: grid;
		gap: 0.5rem;
		min-width: 0;
		margin: 0;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	legend {
		float: left;
		padding: 0;
		font-weight: 600;
		flex: 1;
	}
	.segmented {
		font-size: 0.8125rem;
	}
	.group {
		display: grid;
		gap: 0.4rem;
		min-width: 0;
	}
	.group.nested {
		margin-left: 2.6rem;
		padding: 0.5rem 0.6rem;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--blue);
		border-radius: 6px;
		background: var(--surface);
	}
	.match,
	.row {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		flex-wrap: wrap;
		min-width: 0;
	}
	.select {
		width: auto;
		min-width: 0;
		max-width: 100%;
		min-height: 2rem;
		padding: 0.25rem 0.5rem;
		border: 1px solid var(--rule);
		border-radius: 6px;
		background: var(--raised);
		color: var(--ink);
		font: inherit;
		font-size: 0.875rem;
	}
	input.select {
		width: 9rem;
	}
	input.num {
		width: 5rem;
	}
	input.ref {
		width: 8rem;
		font-family: var(--font-mono);
	}
	.word {
		color: var(--ink-2);
		font-size: 0.875rem;
		min-width: 2.2rem;
	}
	.days {
		display: flex;
		align-items: center;
		gap: 0.3rem;
	}
	.days .word {
		min-width: 0;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.3rem;
	}
	.chip {
		display: inline-flex;
		align-items: center;
		gap: 0.15rem;
		padding: 0.1rem 0.2rem 0.1rem 0.5rem;
		border-radius: 999px;
		background: var(--hover);
		font-size: 0.8125rem;
	}
	.chip .x {
		border: 0;
		background: none;
		color: var(--ink-2);
		cursor: pointer;
		font-size: 0.95rem;
		line-height: 1;
		padding: 0 0.2rem;
	}
	.select.add {
		color: var(--ink-2);
	}
	.x-row {
		margin-left: auto;
	}
	.mark {
		font-weight: 700;
		min-width: 1rem;
		text-align: center;
	}
	.yes {
		color: var(--green);
	}
	.no {
		color: var(--red);
	}
	.adds {
		display: flex;
		gap: 1rem;
		padding-left: 2.6rem;
	}
	.link {
		background: none;
		border: 0;
		padding: 0;
		color: var(--blue);
		font-weight: 600;
		font-size: 0.875rem;
		cursor: pointer;
	}
	.say {
		margin: 0.2rem 0 0;
		padding: 0.45rem 0.6rem;
		border-radius: 6px;
		background: var(--surface);
		font-size: 0.875rem;
	}
	.as-cel summary {
		cursor: pointer;
		font-size: 0.8125rem;
		color: var(--ink-2);
	}
	.cel {
		display: block;
		margin-top: 0.3rem;
		font: 0.75rem/1.4 var(--font-mono);
		color: var(--ink-2);
		overflow-wrap: anywhere;
	}
	.mono {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
	}
	.help {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.try {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.4rem;
		padding-top: 0.4rem;
		border-top: 1px dashed var(--rule);
	}
	.result {
		font-size: 0.875rem;
	}
	.bad {
		color: var(--red);
	}
	/* Narrow (a phone, a settings panel): the pickers share each line evenly instead of leaving one stranded. */
	@container (max-width: 34rem) {
		.row .select,
		.row input.select,
		.row .chips,
		.row .days {
			flex: 1 1 8rem;
		}
		.row .word {
			min-width: 0;
			flex-basis: 100%;
		}
		.row .word:empty {
			display: none;
		}
		.group.nested {
			margin-left: 0.25rem;
		}
		.adds {
			padding-left: 0;
		}
	}
</style>
