<script lang="ts" module>
	/** A record type's lifecycle as the definition editor reads and saves it (apps.Lifecycle). */
	export interface LifecycleDef {
		record_type: string;
		initial: string;
		states: LifecycleState[];
		transitions: LifecycleMove[];
	}
	export interface LifecycleState {
		id: string;
		label: string;
		category: 'open' | 'waiting' | 'done' | 'closed';
		renamed_from?: string;
	}
	export interface LifecycleMove {
		from: string;
		to: string;
		verb: string;
		primary?: boolean;
		automatic?: boolean;
		when?: string;
		error?: string;
		guards?: { when: string; error: string }[];
		/** Counts the conditions read (lookups.name); kept as they are, changed in YAML. */
		lookups?: Record<string, unknown>;
	}
	/** A lifecycle a new type starts with: open, then done. */
	export const blankLifecycle = (recordType: string): LifecycleDef => ({
		record_type: recordType,
		initial: 'new',
		states: [
			{ id: 'new', label: 'New', category: 'open' },
			{ id: 'done', label: 'Done', category: 'done' }
		],
		transitions: [{ from: 'new', to: 'done', verb: 'Finish', primary: true }]
	});
</script>

<script lang="ts">
	import ConditionInput from '$lib/components/ConditionInput.svelte';
	import type { SimpleField } from '$lib/conditions';

	/**
	 * A lifecycle's statuses and the moves between them, as lists (the lifecycle editor's form). Statuses are rows in
	 * their order, each with its category, which is all core code reads; moves are grouped by the status they leave,
	 * each with its button text, where it goes, whether it is the suggested next step or only a workflow's, and the
	 * conditions it needs (the shared condition builder). It changes `value` in place.
	 */
	let { value, readonly, fields }: { value: LifecycleDef; readonly: boolean; fields: SimpleField[] } = $props();

	const categories = [
		{ id: 'open', label: 'Open' },
		{ id: 'waiting', label: 'Waiting' },
		{ id: 'done', label: 'Done' },
		{ id: 'closed', label: 'Closed' }
	] as const;

	// Statuses that exist already keep their ids (records are in them); a new one's id follows its label until saved.
	// svelte-ignore state_referenced_locally
	const existing = new Set(value.states.map((s) => s.id));
	const slug = (s: string) =>
		s
			.trim()
			.toLowerCase()
			.replace(/[^a-z0-9]+/g, '_')
			.replace(/^_+|_+$/g, '')
			.replace(/^(\d)/, 's_$1') || 'status';
	const labelOf = (id: string) => value.states.find((s) => s.id === id)?.label ?? id;

	function rename(st: LifecycleState, label: string) {
		const was = st.id;
		st.label = label;
		if (existing.has(was)) return;
		let id = slug(label);
		for (let n = 2; value.states.some((s) => s !== st && s.id === id); n++) id = `${slug(label)}_${n}`;
		st.id = id;
		for (const t of value.transitions) {
			if (t.from === was) t.from = id;
			if (t.to === was) t.to = id;
		}
		if (value.initial === was) value.initial = id;
	}
	function addState() {
		const st: LifecycleState = { id: '', label: '', category: 'open' };
		value.states.push(st);
		rename(value.states[value.states.length - 1], 'New status');
	}
	function removeState(i: number) {
		const [gone] = value.states.splice(i, 1);
		value.transitions = value.transitions.filter((t) => t.from !== gone.id && t.to !== gone.id);
		if (value.initial === gone.id) value.initial = value.states[0]?.id ?? '';
	}
	function moveState(i: number, by: number) {
		const [st] = value.states.splice(i, 1);
		value.states.splice(i + by, 0, st);
	}

	const movesFrom = (id: string) => value.transitions.filter((t) => t.from === id);
	function addMove(from: string) {
		const to = value.states.find((s) => s.id !== from)?.id ?? from;
		value.transitions.push({ from, to, verb: `Move to ${labelOf(to)}` });
	}
	function removeMove(t: LifecycleMove) {
		value.transitions = value.transitions.filter((x) => x !== t);
	}
	/** The suggested next step: one per status. */
	function suggest(t: LifecycleMove) {
		const on = !t.primary;
		for (const x of value.transitions) if (x.from === t.from) x.primary = undefined;
		t.primary = on || undefined;
	}

	// A move's conditions: when and error, then guards, shown as one list.
	type Condition = { when: string; error: string };
	const conditionsOf = (t: LifecycleMove): Condition[] => [...(t.when ? [{ when: t.when, error: t.error ?? '' }] : []), ...(t.guards ?? [])];
	function setConditions(t: LifecycleMove, list: Condition[]) {
		const [first, ...rest] = list;
		t.when = first?.when || undefined;
		t.error = first?.when ? first.error : undefined;
		t.guards = rest.length ? rest : undefined;
	}
	let opened = $state<Set<LifecycleMove>>(new Set());
	function toggle(t: LifecycleMove) {
		const next = new Set(opened);
		if (next.has(t)) next.delete(t);
		else next.add(t);
		opened = next;
	}
</script>

<div class="lifecycle">
	<section aria-labelledby="statuses-h">
		<div class="head">
			<h2 id="statuses-h">Statuses</h2>
			<span class="hint">Core code reads only each status's category. A status in use keeps its id.</span>
		</div>
		<ol class="states">
			{#each value.states as st, i (i)}
				<li>
					<span class="order">
						<button type="button" class="icon" aria-label="Move {st.label} up" disabled={readonly || i === 0} onclick={() => moveState(i, -1)}>↑</button>
						<button type="button" class="icon" aria-label="Move {st.label} down" disabled={readonly || i === value.states.length - 1} onclick={() => moveState(i, 1)}>↓</button>
					</span>
					<span class="dot {st.category}" aria-hidden="true"></span>
					<label class="sr-only" for="state-{i}">Label of status {i + 1}</label>
					<input id="state-{i}" class="input" value={st.label} disabled={readonly} oninput={(e) => rename(st, e.currentTarget.value)} required />
					<code class="id">{st.id}</code>
					<div class="segmented" role="group" aria-label="Category of {st.label}">
						{#each categories as c (c.id)}
							<button type="button" aria-pressed={st.category === c.id} disabled={readonly} onclick={() => (st.category = c.id)}>{c.label}</button>
						{/each}
					</div>
					<label class="start"><input type="radio" name="initial" checked={value.initial === st.id} disabled={readonly} onchange={() => (value.initial = st.id)} /> Starts here</label>
					<button type="button" class="icon" aria-label="Remove {st.label}" disabled={readonly || value.states.length < 2} onclick={() => removeState(i)}>✕</button>
				</li>
			{/each}
		</ol>
		{#if !readonly}<button type="button" class="btn small" onclick={addState}>Add a status</button>{/if}
	</section>

	<section aria-labelledby="moves-h">
		<div class="head">
			<h2 id="moves-h">Moves</h2>
			<span class="hint">What can be done from each status. ★ is the suggested next step.</span>
		</div>
		{#each value.states as st (st.id)}
			{@const moves = movesFrom(st.id)}
			<details class="from" open>
				<summary><span class="dot {st.category}" aria-hidden="true"></span>From {st.label} <span class="count">{moves.length ? `${moves.length} ${moves.length === 1 ? 'move' : 'moves'}` : 'no moves'}</span></summary>
				{#if moves.length}
					<div class="moves" role="list" aria-label="Moves from {st.label}">
						{#each moves as t, mi (t)}
							{@const conds = conditionsOf(t)}
							<div class="move" role="listitem">
								<label class="sr-only" for="verb-{st.id}-{mi}">Button text</label>
								<input id="verb-{st.id}-{mi}" class="input" bind:value={t.verb} disabled={readonly} placeholder="Button text" />
								<span aria-hidden="true">→</span>
								<select class="input" bind:value={t.to} disabled={readonly} aria-label="Goes to">
									{#each value.states.filter((s) => s.id !== st.id) as s (s.id)}<option value={s.id}>{s.label}</option>{/each}
								</select>
								<button type="button" class="star" aria-pressed={!!t.primary} aria-label="The suggested next step" title="The suggested next step" disabled={readonly} onclick={() => suggest(t)}>{t.primary ? '★' : '☆'}</button>
								<label class="check"><input type="checkbox" checked={!!t.automatic} disabled={readonly} onchange={(e) => (t.automatic = e.currentTarget.checked || undefined)} /> Only a workflow</label>
								<button type="button" class="link" aria-expanded={opened.has(t)} onclick={() => toggle(t)}>{conds.length ? `${conds.length} ${conds.length === 1 ? 'condition' : 'conditions'}` : 'Always'}</button>
								<button type="button" class="icon" aria-label="Remove the move {t.verb}" disabled={readonly} onclick={() => removeMove(t)}>✕</button>
								{#if opened.has(t)}
									<div class="conditions">
										{#each conds as c, ci (ci)}
											<div class="condition">
												<ConditionInput
													legend="Allowed"
													bind:expression={() => c.when, (v) => setConditions(t, conds.map((x, xi) => (xi === ci ? { ...x, when: v } : x)))}
													empty="always"
													{fields}
												/>
												<label class="field">
													<span>Otherwise say</span>
													<input class="input" value={c.error} disabled={readonly} oninput={(e) => setConditions(t, conds.map((x, xi) => (xi === ci ? { ...x, error: e.currentTarget.value } : x)))} />
												</label>
												{#if !readonly}<button type="button" class="link" onclick={() => setConditions(t, conds.filter((_, xi) => xi !== ci))}>Remove this condition</button>{/if}
											</div>
										{/each}
										{#if t.lookups && Object.keys(t.lookups).length}
											<p class="hint">It also counts records ({Object.keys(t.lookups).join(', ')}) for its conditions: change those in YAML.</p>
										{/if}
										{#if !readonly}
											<button type="button" class="btn small" onclick={() => setConditions(t, [...conds, { when: '', error: '' }])}>{conds.length ? 'Another condition' : 'Add a condition'}</button>
										{/if}
									</div>
								{/if}
							</div>
						{/each}
					</div>
				{/if}
				{#if !readonly && value.states.length > 1}<button type="button" class="btn small add" onclick={() => addMove(st.id)}>Add a move from {st.label}</button>{/if}
			</details>
		{/each}
	</section>
</div>

<style>
	.lifecycle {
		display: grid;
		gap: 1.5rem;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.25rem 1rem;
		margin-bottom: 0.5rem;
	}
	h2 {
		font: 650 1rem/1.3 var(--font-display);
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.states {
		list-style: none;
		margin: 0 0 0.5rem;
		padding: 0;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
	}
	.states li {
		display: grid;
		grid-template-columns: auto auto minmax(8rem, 1fr) minmax(5rem, auto) auto auto auto;
		align-items: center;
		gap: 0.6rem;
		padding: 0.45rem 0.6rem;
		border-bottom: 1px solid var(--rule);
	}
	.states li:last-child {
		border-bottom: 0;
	}
	.order {
		display: inline-flex;
	}
	.id {
		font-size: 0.78rem;
		color: var(--ink-2);
	}
	.start {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.85rem;
		white-space: nowrap;
	}
	.dot {
		width: 0.6rem;
		height: 0.6rem;
		border-radius: 50%;
	}
	.dot.open {
		background: var(--blue);
	}
	.dot.waiting {
		background: var(--marker);
	}
	.dot.done {
		background: var(--green);
	}
	.dot.closed {
		background: var(--ink-2);
	}
	.from {
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		margin-bottom: 0.6rem;
		background: var(--raised);
	}
	.from summary {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.55rem 0.75rem;
		background: var(--surface);
		font-weight: 600;
		font-size: 0.9rem;
		cursor: pointer;
		border-radius: var(--radius);
	}
	.count {
		margin-left: auto;
		font-weight: 400;
		font-size: 0.8rem;
		color: var(--ink-2);
	}
	.move {
		display: grid;
		grid-template-columns: minmax(8rem, 1fr) auto minmax(8rem, 12rem) auto auto auto auto;
		align-items: center;
		gap: 0.6rem;
		padding: 0.45rem 0.75rem;
		border-top: 1px solid var(--rule);
	}
	.star {
		border: 0;
		background: none;
		font-size: 1.15rem;
		line-height: 1;
		color: var(--marker-ink);
		cursor: pointer;
	}
	.star[aria-pressed='false'] {
		color: var(--ink-2);
	}
	.check {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.85rem;
		white-space: nowrap;
	}
	.link {
		border: 0;
		background: none;
		padding: 0;
		color: var(--blue);
		font: inherit;
		font-size: 0.85rem;
		cursor: pointer;
		white-space: nowrap;
	}
	.icon {
		border: 0;
		background: none;
		color: var(--ink-2);
		cursor: pointer;
		padding: 0.15rem 0.3rem;
		border-radius: var(--radius);
	}
	.icon:hover:not(:disabled) {
		background: var(--hover);
		color: var(--ink);
	}
	.icon:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.conditions {
		grid-column: 1 / -1;
		display: grid;
		gap: 0.75rem;
		padding: 0.75rem;
		border-radius: var(--radius);
		background: var(--surface);
	}
	.condition {
		display: grid;
		gap: 0.5rem;
		padding-bottom: 0.75rem;
		border-bottom: 1px solid var(--rule);
	}
	.field {
		display: grid;
		gap: 0.25rem;
	}
	.field span {
		font-size: 0.8125rem;
		font-weight: 600;
	}
	.small {
		height: 2rem;
		font-size: 0.82rem;
		justify-self: start;
	}
	.add {
		margin: 0.5rem 0.75rem 0.65rem;
	}
	@media (max-width: 48rem) {
		.states li,
		.move {
			grid-template-columns: minmax(0, 1fr) auto;
		}
	}
</style>
