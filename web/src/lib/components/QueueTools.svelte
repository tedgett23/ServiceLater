<script lang="ts">
	import PersonPicker from './PersonPicker.svelte';
	import { groups } from '$lib/groups.svelte';
	import { organizations } from '$lib/organizations.svelte';
	import { priorityLabel } from '$lib/format';
	import { filterKey, queue, type QueueFilter } from '$lib/queue.svelte';
	import { sortLabels, type Column } from '$lib/queueColumns';
	import type { Category } from '$lib/types';

	/**
	 * Sort, Filter and Fields for the queue, and the filters in force as chips. `folded` is the narrow list beside a
	 * record: Fields then picks what each row shows under its title, and Sort stands in for the table's headings.
	 */
	let { columns, folded, staff }: { columns: Column[]; folded: boolean; staff: boolean } = $props();

	let open = $state<'sort' | 'filter' | 'fields' | null>(null);
	let root: HTMLElement;

	function toggle(which: 'sort' | 'filter' | 'fields') {
		open = open === which ? null : which;
		if (open === 'filter') {
			void groups.ensure();
			void organizations.ensure().catch(() => {});
			if (!editing) pick(kinds[0]?.id ?? 'priority');
		}
	}
	function onWindowClick(e: MouseEvent) {
		if (open && !root.contains(e.target as Node)) open = null;
	}
	// Escape closes an open menu first; the page sees defaultPrevented and leaves the record open.
	function onKey(e: KeyboardEvent) {
		if (e.key === 'Escape' && open) {
			e.preventDefault();
			open = null;
		}
	}

	// Sort: every column's key once, and SLA due.
	const sorts = $derived([...new Map(columns.map((c) => [c.sort, c.sort === 'due' ? sortLabels.due : c.label])).entries()]);
	const firstWay = (sort: string) => sort === 'created' || sort === 'updated' || sort === 'number';
	const wayLabel = (sort: string, desc: boolean) =>
		sort === 'due'
			? 'Breached first, then soonest due'
			: sort === 'created' || sort === 'updated'
				? desc ? 'Newest first' : 'Oldest first'
				: sort === 'number'
					? desc ? 'Highest first' : 'Lowest first'
					: sort === 'priority'
						? desc ? 'Least urgent first' : 'Most urgent first'
						: desc ? 'Z to A' : 'A to Z';

	// Fields: the table's columns, or the narrow row's second line (the title is always there).
	const list = $derived(folded ? queue.line : queue.columns);
	const offered = $derived(folded ? columns.filter((c) => c.id !== 'title') : columns);
	const chosen = $derived(list.map((id) => offered.find((c) => c.id === id)).filter((c): c is Column => !!c));
	const rest = $derived(offered.filter((c) => !list.includes(c.id)));
	function setList(next: string[]) {
		if (folded) queue.setLine(next);
		else queue.setColumns(next.length ? next : ['title']);
	}
	function move(id: string, by: number) {
		const next = [...list];
		const i = next.indexOf(id);
		const j = i + by;
		if (j < 0 || j >= next.length) return;
		[next[i], next[j]] = [next[j], next[i]];
		setList(next);
	}
	function resetFields() {
		if (folded) queue.setLine(['reference', 'status', 'sla', 'requester', 'group', 'assignee']);
		else queue.setColumns(['reference', 'title', 'priority', 'status', 'sla', 'requester', 'group', 'assignee', 'created', 'updated']);
	}

	// Filter: what can be filtered on. Who it is assigned to is the view's to say on Mine and Unassigned.
	const categories: { id: Category; label: string }[] = [
		{ id: 'open', label: 'Open' },
		{ id: 'waiting', label: 'Waiting' },
		{ id: 'done', label: 'Done' },
		{ id: 'closed', label: 'Closed' }
	];
	const filterable = (c: Column) => !!c.field && ['choice', 'boolean', 'text'].includes(c.field.type);
	const kinds = $derived([
		{ id: 'priority', label: 'Priority' },
		{ id: 'state', label: 'State' },
		...(staff
			? [
					{ id: 'assignee', label: 'Assigned to' },
					{ id: 'group', label: 'Assignment group' },
					{ id: 'requester', label: 'Requested by' },
					...(organizations.list.length ? [{ id: 'organization', label: 'Organization' }] : []),
					{ id: 'breached', label: 'SLA breached' }
				]
			: []),
		{ id: 'created', label: 'Created' },
		{ id: 'updated', label: 'Updated' },
		...columns.filter(filterable).map((c) => ({ id: `field:${c.field!.name}`, label: c.label }))
	]);

	let editing = $state('');
	let draft = $state<{ values: (string | number)[]; value: string; name: string; after: string; before: string }>({
		values: [],
		value: '',
		name: '',
		after: '',
		before: ''
	});
	const fieldCol = $derived(editing.startsWith('field:') ? columns.find((c) => c.id === `fields.${editing.slice(6)}`) : undefined);

	/** Start editing a kind of filter, from the one in force if there is one. */
	function pick(kind: string) {
		editing = kind;
		const f = queue.filters.find((x) => filterKey(x) === kind);
		draft = { values: [], value: '', name: '', after: '', before: '' };
		if (!f) {
			if (kind === 'assignee' || kind === 'requester') draft.value = 'me';
			if (kind === 'group') draft.value = 'mine';
			if (kind === 'organization') draft.value = organizations.list[0]?.id ?? 'none';
			if (kind.startsWith('field:')) {
				const c = columns.find((x) => x.id === `fields.${kind.slice(6)}`);
				draft.value = c?.field?.type === 'boolean' ? 'true' : (c?.field?.options?.[0]?.value ?? '');
			}
			return;
		}
		if (f.kind === 'priority' || f.kind === 'state') draft.values = [...f.values];
		else if (f.kind === 'assignee' || f.kind === 'group' || f.kind === 'requester' || f.kind === 'organization')
			draft = { ...draft, value: f.value, name: f.name };
		else if (f.kind === 'created' || f.kind === 'updated') draft = { ...draft, after: f.after ?? '', before: f.before ?? '' };
		else if (f.kind === 'field') draft.value = f.value;
	}
	function edit(f: QueueFilter) {
		open = 'filter';
		void groups.ensure();
		pick(filterKey(f));
	}

	const person = (v: string) => (v === 'me' ? 'me' : v === 'none' ? 'nobody' : v === 'mine' ? 'my groups' : '');
	/** The filter being edited, or null while it is not complete. */
	const built = $derived.by((): QueueFilter | null => {
		const k = editing;
		if (k === 'priority') return draft.values.length ? { kind: 'priority', values: [...draft.values].sort() as (1 | 2 | 3 | 4)[] } : null;
		if (k === 'state') return draft.values.length ? { kind: 'state', values: draft.values as Category[] } : null;
		if (k === 'assignee' || k === 'requester' || k === 'group') {
			if (!draft.value || draft.value === 'person') return null;
			const name = person(draft.value) || (k === 'group' ? (groups.list.find((g) => g.id === draft.value)?.name ?? '') : draft.name);
			return { kind: k, value: draft.value, name };
		}
		if (k === 'organization') {
			if (!draft.value) return null;
			return { kind: k, value: draft.value, name: draft.value === 'none' ? '' : organizations.name(draft.value) };
		}
		if (k === 'breached') return { kind: 'breached' };
		if (k === 'created' || k === 'updated') return draft.after || draft.before ? { kind: k, after: draft.after || undefined, before: draft.before || undefined } : null;
		if (fieldCol?.field) {
			const f = fieldCol.field;
			if (draft.value === '') return null;
			const text = f.type === 'boolean' ? (draft.value === 'true' ? 'Yes' : 'No') : (f.options?.find((o) => o.value === draft.value)?.label ?? draft.value);
			return { kind: 'field', name: f.name, label: f.label, value: draft.value, text };
		}
		return null;
	});
	function apply(e: SubmitEvent) {
		e.preventDefault();
		if (!built) return;
		queue.putFilter(built);
		open = null;
	}

	const day = (d: string) => new Date(`${d}T12:00`).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
	function chipText(f: QueueFilter): string {
		switch (f.kind) {
			case 'priority':
				return `Priority: ${f.values.map((v) => priorityLabel[v]).join(', ')}`;
			case 'state':
				return `State: ${f.values.map((v) => categories.find((c) => c.id === v)?.label ?? v).join(', ')}`;
			case 'assignee':
				return `Assigned to ${f.name}`;
			case 'group':
				return f.value === 'none' ? 'No assignment group' : `Group: ${f.name}`;
			case 'requester':
				return `Requested by ${f.name}`;
			case 'organization':
				return f.value === 'none' ? 'No organization' : `Organization: ${f.name}`;
			case 'breached':
				return 'SLA breached';
			case 'created':
			case 'updated': {
				const what = f.kind === 'created' ? 'Created' : 'Updated';
				if (f.after && f.before) return `${what} ${day(f.after)} – ${day(f.before)}`;
				return f.after ? `${what} since ${day(f.after)}` : `${what} until ${day(f.before!)}`;
			}
			case 'field':
				return `${f.label}: ${f.text}`;
		}
	}
	function toggleValue(v: string | number) {
		draft.values = draft.values.includes(v) ? draft.values.filter((x) => x !== v) : [...draft.values, v];
	}
</script>

<svelte:window onclick={onWindowClick} onkeydown={onKey} />

<div class="qtools" bind:this={root}>
	<div class="buttons">
		{#if folded}
			<button class="btn small" aria-expanded={open === 'sort'} onclick={() => toggle('sort')} title={wayLabel(queue.sort, queue.desc)}>
				Sort: {queue.sortLabel()}<span aria-hidden="true">{queue.sort === 'due' ? '' : queue.desc ? ' ↓' : ' ↑'}</span>
			</button>
		{/if}
		<button class="btn small" class:on={queue.filters.length > 0} aria-expanded={open === 'filter'} onclick={() => toggle('filter')}>
			Filter{#if queue.filters.length}<span class="count">{queue.filters.length}</span>{/if}
		</button>
		<button class="btn small" aria-expanded={open === 'fields'} onclick={() => toggle('fields')}>Fields</button>
	</div>

	{#if queue.filters.length}
		<ul class="chips" aria-label="Filters">
			{#each queue.filters as f (filterKey(f))}
				{@const idle = queue.overridden(f)}
				<li class="chip" class:idle title={idle ? 'This view already decides that' : undefined}>
					<button class="chip-edit" onclick={() => edit(f)}>{chipText(f)}</button>
					<button class="chip-x" onclick={() => queue.dropFilter(filterKey(f))} aria-label="Remove filter {chipText(f)}">×</button>
				</li>
			{/each}
		</ul>
	{/if}

	{#if open === 'sort'}
		<div class="pop" role="dialog" aria-label="Sort">
			<fieldset>
				<legend>Sort by</legend>
				{#each sorts as [key, label] (key)}
					<label class="opt">
						<input type="radio" name="queue-sort" checked={queue.sort === key} onchange={() => queue.setSort(key, firstWay(key))} />
						{label}
					</label>
				{/each}
			</fieldset>
			{#if queue.sort !== 'due'}
				<button class="btn small way" onclick={() => queue.setSort(queue.sort, !queue.desc)}>
					{wayLabel(queue.sort, queue.desc)} <span aria-hidden="true">⇅</span>
				</button>
			{/if}
		</div>
	{:else if open === 'fields'}
		<div class="pop wide" role="dialog" aria-label={folded ? 'Fields under each title' : 'Columns'}>
			<p class="legend">{folded ? 'Shown under each title' : 'Columns, in order'}</p>
			<ul class="fields">
				{#each chosen as c, i (c.id)}
					<li>
						<label class="opt"><input type="checkbox" checked onchange={() => setList(list.filter((x) => x !== c.id))} />{c.label}</label>
						<span class="moves">
							<button class="icon" disabled={i === 0} onclick={() => move(c.id, -1)} aria-label="Move {c.label} up">↑</button>
							<button class="icon" disabled={i === chosen.length - 1} onclick={() => move(c.id, 1)} aria-label="Move {c.label} down">↓</button>
						</span>
					</li>
				{/each}
			</ul>
			{#if rest.length}
				<p class="legend">More</p>
				<ul class="fields">
					{#each rest as c (c.id)}
						<li><label class="opt"><input type="checkbox" onchange={() => setList([...list, c.id])} />{c.label}</label></li>
					{/each}
				</ul>
			{/if}
			<button class="link" onclick={resetFields}>Back to the usual {folded ? 'fields' : 'columns'}</button>
		</div>
	{:else if open === 'filter'}
		<div class="pop wide" role="dialog" aria-label="Filter">
		<form class="stack" onsubmit={apply}>
			<label class="field">
				<span>Filter on</span>
				<select value={editing} onchange={(e) => pick(e.currentTarget.value)}>
					{#each kinds as k (k.id)}<option value={k.id}>{k.label}</option>{/each}
				</select>
			</label>

			{#if editing === 'priority'}
				<fieldset>
					<legend class="sr-only">Priorities</legend>
					{#each [1, 2, 3, 4] as p (p)}
						<label class="opt"><input type="checkbox" checked={draft.values.includes(p)} onchange={() => toggleValue(p)} />{priorityLabel[p as 1]}</label>
					{/each}
				</fieldset>
			{:else if editing === 'state'}
				<fieldset>
					<legend class="sr-only">States</legend>
					{#each categories as c (c.id)}
						<label class="opt"><input type="checkbox" checked={draft.values.includes(c.id)} onchange={() => toggleValue(c.id)} />{c.label}</label>
					{/each}
				</fieldset>
			{:else if editing === 'assignee' || editing === 'requester'}
				{@const isPerson = !['me', 'none'].includes(draft.value)}
				<fieldset>
					<legend class="sr-only">{editing === 'assignee' ? 'Assigned to' : 'Requested by'}</legend>
					<label class="opt"><input type="radio" name="who" checked={draft.value === 'me'} onchange={() => (draft.value = 'me')} />Me</label>
					{#if editing === 'assignee'}
						<label class="opt"><input type="radio" name="who" checked={draft.value === 'none'} onchange={() => (draft.value = 'none')} />Nobody</label>
					{/if}
					<label class="opt"><input type="radio" name="who" checked={isPerson} onchange={() => (draft = { ...draft, value: 'person', name: '' })} />Someone else</label>
				</fieldset>
				{#if isPerson}
					<PersonPicker
						id="queue-filter-person"
						label="Person"
						value={draft.value === 'person' ? null : draft.value}
						name={draft.name}
						clearable={false}
						onchange={(id, name) => (draft = { ...draft, value: id ?? 'person', name: name ?? '' })}
					/>
				{/if}
			{:else if editing === 'group'}
				<label class="field">
					<span>Group</span>
					<select bind:value={draft.value}>
						<option value="mine">My groups</option>
						<option value="none">No group</option>
						{#each groups.list as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
					</select>
				</label>
			{:else if editing === 'organization'}
				<label class="field">
					<span>Organization</span>
					<select bind:value={draft.value}>
						<option value="none">None (your own)</option>
						{#each organizations.list as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
					</select>
				</label>
			{:else if editing === 'breached'}
				<p class="note">Only records with an SLA that was missed.</p>
			{:else if editing === 'created' || editing === 'updated'}
				<div class="dates">
					<label class="field"><span>From</span><input type="date" bind:value={draft.after} max={draft.before || undefined} /></label>
					<label class="field"><span>To</span><input type="date" bind:value={draft.before} min={draft.after || undefined} /></label>
				</div>
			{:else if fieldCol?.field}
				{@const f = fieldCol.field}
				<label class="field">
					<span>{f.label} is</span>
					{#if f.type === 'boolean'}
						<select bind:value={draft.value}><option value="true">Yes</option><option value="false">No</option></select>
					{:else if f.type === 'choice'}
						<select bind:value={draft.value}>
							{#each f.options ?? [] as o (o.value)}{#if o.value}<option value={o.value}>{o.label}</option>{/if}{/each}
						</select>
					{:else}
						<input type="text" bind:value={draft.value} placeholder="Exactly this text" />
					{/if}
				</label>
			{/if}

			<div class="actions">
				{#if queue.filters.some((f) => filterKey(f) === editing)}
					<button type="button" class="btn small" onclick={() => { queue.dropFilter(editing); open = null; }}>Remove</button>
				{/if}
				<button type="submit" class="btn small primary" disabled={!built}>
					{queue.filters.some((f) => filterKey(f) === editing) ? 'Change filter' : 'Add filter'}
				</button>
			</div>
		</form>
		</div>
	{/if}
</div>

<style>
	.qtools {
		display: contents;
	}
	.buttons {
		display: flex;
		gap: 0.375rem;
		flex: none;
	}
	.small {
		min-height: 2rem;
		padding: 0 0.6rem;
		font-size: 0.8125rem;
		box-shadow: none;
		white-space: nowrap;
	}
	.on {
		border-color: var(--blue);
		color: var(--blue);
	}
	.count {
		min-width: 1.1rem;
		padding: 0 0.3rem;
		border-radius: 999px;
		background: var(--blue);
		color: var(--on-blue);
		font-size: 0.6875rem;
		line-height: 1.1rem;
	}
	.chips {
		flex: 1 1 100%;
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.chip {
		display: inline-flex;
		align-items: center;
		border-radius: 999px;
		background: var(--blue-soft);
		color: var(--blue);
		font-size: 0.75rem;
		font-weight: 550;
	}
	.chip.idle {
		opacity: 0.55;
		text-decoration: line-through;
	}
	.chip button {
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		cursor: pointer;
	}
	.chip-edit {
		padding: 0.2rem 0.25rem 0.2rem 0.65rem;
	}
	.chip-x {
		padding: 0.2rem 0.55rem 0.2rem 0.25rem;
		font-size: 0.9rem !important;
		line-height: 1;
	}
	.pop {
		position: absolute;
		z-index: 20;
		top: calc(100% - 0.25rem);
		right: 0.75rem;
		display: grid;
		gap: 0.6rem;
		width: 16rem;
		max-height: min(70vh, 32rem);
		overflow-y: auto;
		padding: 0.75rem;
		border: 1px solid var(--rule);
		border-radius: 10px;
		background: var(--raised);
		box-shadow: var(--shadow-pop);
		font-size: 0.875rem;
	}
	.stack {
		display: grid;
		gap: 0.6rem;
	}
	.pop.wide {
		width: 19rem;
	}
	fieldset {
		display: grid;
		gap: 0.1rem;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend,
	.legend {
		margin: 0 0 0.25rem;
		padding: 0;
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--ink-2);
	}
	.opt {
		display: flex;
		align-items: center;
		gap: 0.55rem;
		flex: 1;
		padding: 0.3rem 0.35rem;
		border-radius: 6px;
		cursor: pointer;
	}
	.opt:hover {
		background: var(--hover);
	}
	.way {
		justify-self: start;
	}
	.fields {
		display: grid;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.fields li {
		display: flex;
		align-items: center;
	}
	.moves {
		display: flex;
	}
	.icon {
		width: 1.75rem;
		height: 1.75rem;
		border: 0;
		border-radius: 6px;
		background: none;
		color: var(--ink-2);
		cursor: pointer;
	}
	.icon:hover:not(:disabled) {
		background: var(--hover);
		color: var(--ink);
	}
	.icon:disabled {
		opacity: 0.3;
		cursor: default;
	}
	.link {
		justify-self: start;
		border: 0;
		background: none;
		padding: 0;
		color: var(--blue);
		font: inherit;
		font-size: 0.8125rem;
		font-weight: 550;
		cursor: pointer;
	}
	.dates {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.5rem;
	}
	.note {
		margin: 0;
		color: var(--ink-2);
	}
	.actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.4rem;
	}
</style>
