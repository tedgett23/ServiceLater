<script lang="ts">
	import { untrack } from 'svelte';
	import FieldSettings from '$lib/components/FieldSettings.svelte';
	import { questionTypes, type DefField } from '$lib/catalogEditor';
	import type { SimpleField } from '$lib/conditions';

	/**
	 * An ordered list of fields with no layout of its own (a CMDB class's fields, the fields an app adds to another's
	 * record type): rows like the form editor's, each opening the same field settings. Fields there when it loaded keep
	 * their names (values are kept by name).
	 */
	let {
		fields = $bindable(),
		readonly = false,
		noun = 'field',
		conditions = true,
		required = true,
		mask = true,
		history = false,
		prefix = '',
		condFields = []
	}: {
		fields: DefField[];
		readonly?: boolean;
		noun?: string;
		/** As FieldSettings: what may be set on each. */
		conditions?: boolean;
		required?: boolean;
		mask?: boolean;
		history?: boolean;
		/** What every name must start with. */
		prefix?: string;
		/** What conditions can test. */
		condFields?: SimpleField[];
	} = $props();

	const saved = untrack(() => new Set(fields.map((f) => f.name)));
	let open = $state<string | null>(null);
	const typeLabel = (t?: string) => questionTypes.find((q) => q.type === t)?.label ?? t ?? '';
	const labelOf = (f: DefField) => f.label || f.name;

	function add() {
		const taken = fields.map((f) => f.name);
		let name = `${prefix}field`;
		for (let n = 2; taken.includes(name); n++) name = `${prefix}field_${n}`;
		fields = [...fields, { name, type: 'text', label: '' }];
		open = name;
	}
	function move(i: number, by: -1 | 1) {
		const next = [...fields];
		[next[i], next[i + by]] = [next[i + by], next[i]];
		fields = next;
	}
	function remove(i: number) {
		if (open === fields[i].name) open = null;
		fields = fields.filter((_, j) => j !== i);
	}
</script>

<ul class="list" aria-label="{noun[0].toUpperCase()}{noun.slice(1)}s">
	{#each fields as f, i (i)}
		<li class="frow" class:sel={open === f.name}>
			<button type="button" class="name" aria-expanded={open === f.name} onclick={() => (open = open === f.name ? null : f.name)}>
				{labelOf(f) || `New ${noun}`}
			</button>
			<span class="tag type">{typeLabel(f.type)}</span>
			<code class="tag">{f.name}</code>
			<span class="space"></span>
			{#if f.required}<span class="tag">required</span>{/if}
			{#if !readonly}
				<span class="moves">
					<button type="button" class="btn quiet" disabled={i === 0} onclick={() => move(i, -1)} aria-label="Move {labelOf(f)} up">↑</button>
					<button type="button" class="btn quiet" disabled={i === fields.length - 1} onclick={() => move(i, 1)} aria-label="Move {labelOf(f)} down">↓</button>
					<button type="button" class="btn quiet" onclick={() => remove(i)} aria-label="Remove {labelOf(f)}">×</button>
				</span>
			{/if}
		</li>
		{#if open === f.name}
			<li class="expand" aria-label="Settings for {labelOf(f)}">
				<fieldset disabled={readonly}>
					<FieldSettings
						bind:field={fields[i]}
						saved={saved.has(f.name)}
						others={fields.filter((_, j) => j !== i).map((x) => x.name)}
						fields={condFields}
						{conditions}
						{required}
						{mask}
						{history}
						{prefix}
						onrename={(_, to) => (open = to)}
					/>
				</fieldset>
			</li>
		{/if}
	{:else}
		<li class="empty">No {noun}s yet.</li>
	{/each}
</ul>
{#if !readonly}
	<button type="button" class="btn add" onclick={add}>Add a {noun}</button>
{/if}

<style>
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		overflow: hidden;
	}
	.frow {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		flex-wrap: wrap;
		padding: 0.4rem 0.6rem;
		border-bottom: 1px solid var(--rule);
		background: var(--ground);
	}
	.list > li:last-child {
		border-bottom: 0;
	}
	.frow.sel {
		background: var(--blue-soft);
		box-shadow: inset 3px 0 0 var(--blue);
	}
	.name {
		background: none;
		border: 0;
		padding: 0;
		font: inherit;
		color: var(--ink);
		cursor: pointer;
		text-align: left;
	}
	.name:hover {
		text-decoration: underline;
	}
	.space {
		flex: 1;
	}
	.tag {
		font-size: 0.75rem;
		color: var(--ink-2);
		white-space: nowrap;
	}
	.tag.type {
		font-family: var(--font-mono);
		background: var(--hover);
		padding: 0 0.35rem;
		border-radius: 5px;
	}
	.moves {
		display: inline-flex;
		gap: 0.1rem;
	}
	.moves .btn {
		min-height: 1.75rem;
		padding: 0 0.4rem;
	}
	.expand {
		padding: 0.75rem;
		border-bottom: 1px solid var(--rule);
		background: var(--surface);
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.empty {
		padding: 0.75rem;
		color: var(--ink-2);
		font-size: 0.875rem;
	}
	.add {
		justify-self: start;
	}
</style>
