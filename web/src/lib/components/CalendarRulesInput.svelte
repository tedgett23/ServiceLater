<script lang="ts">
	import { untrack } from 'svelte';
	import { calendarChoice } from '$lib/calendars';
	import type { SimpleField } from '$lib/conditions';
	import ConditionInput from './ConditionInput.svelte';
	import type { BusinessCalendar, CalendarRule } from '$lib/types';

	/**
	 * Which hours an SLA counts: rules in order, the first whose condition holds deciding, then what every other record
	 * counts. Starts from `rules` (key it to start again) and tells `onchange` the whole list after every change, the
	 * last rule always the one that holds for the rest.
	 */
	let {
		rules: initial,
		calendars,
		fields,
		readonly = false,
		onchange
	}: {
		rules: CalendarRule[];
		calendars: BusinessCalendar[];
		/** What the conditions can test for the SLA's records. */
		fields: SimpleField[];
		readonly?: boolean;
		onchange: (rules: CalendarRule[]) => void;
	} = $props();

	interface Row {
		id: number;
		when: string;
		use: string;
	}
	let next = 0;
	/** The rules before the last, and what the rest count (the last rule, which always holds). */
	function rowsOf(rules: CalendarRule[]) {
		const all = rules.map((r) => ({ id: next++, when: r.when ?? '', use: r.use }));
		const last = all.at(-1);
		if (!last || last.when || last.use === 'group') return { rules: all, otherwise: '24x7' }; // nothing else matches: every hour
		return { rules: all.slice(0, -1), otherwise: last.use };
	}
	const start = untrack(() => rowsOf(initial));
	let rows = $state<Row[]>(start.rules);
	let otherwise = $state(start.otherwise);

	const wanted = $derived<CalendarRule[]>([...rows.map((r) => (r.when.trim() ? { when: r.when.trim(), use: r.use } : { use: r.use })), { use: otherwise }]);
	let told = untrack(() => JSON.stringify(wanted));
	$effect(() => {
		const now = JSON.stringify(wanted);
		if (now === told) return;
		told = now;
		untrack(() => onchange($state.snapshot(wanted)));
	});

	function move(i: number, by: number) {
		const [r] = rows.splice(i, 1);
		rows.splice(i + by, 0, r);
	}

	const known = $derived(new Set(calendars.map((c) => c.name)));
</script>

{#snippet choices(value: string, withGroup: boolean)}
	<option value="24x7">Every hour · 24×7</option>
	{#each calendars as c (c.id)}<option value={c.name}>{calendarChoice(c)}</option>{/each}
	{#if withGroup}<option value="group">The assignment group's own hours, if it has them</option>{/if}
	{#if value !== '24x7' && value !== 'group' && !known.has(value)}<option {value}>{value} (no such calendar: every hour counts)</option>{/if}
{/snippet}

<ol class="rules">
	{#each rows as r, i (r.id)}
		<li class="rule">
			<span class="n" aria-hidden="true">{i + 1}</span>
			<div class="body">
				<ConditionInput legend="Rule {i + 1}" bind:expression={r.when} empty="always" {fields} />
				<label class="use">
					<span>count</span>
					<select class="input" bind:value={r.use} disabled={readonly} aria-label="Rule {i + 1}: hours">{@render choices(r.use, true)}</select>
				</label>
			</div>
			{#if !readonly}
				<div class="order">
					<button type="button" class="btn quiet" aria-label="Move rule {i + 1} up" disabled={i === 0} onclick={() => move(i, -1)}>↑</button>
					<button type="button" class="btn quiet" aria-label="Move rule {i + 1} down" disabled={i === rows.length - 1} onclick={() => move(i, 1)}>↓</button>
					<button type="button" class="btn quiet" aria-label="Remove rule {i + 1}" onclick={() => rows.splice(i, 1)}>×</button>
				</div>
			{/if}
		</li>
	{/each}
	<li class="rule last">
		<span class="n" aria-hidden="true">→</span>
		<label class="use">
			<span>{rows.length ? 'Otherwise count' : 'Always count'}</span>
			<select class="input" bind:value={otherwise} disabled={readonly} aria-label="{rows.length ? 'Otherwise' : 'Always'}: hours">{@render choices(otherwise, false)}</select>
		</label>
	</li>
</ol>
{#if !readonly}
	<button type="button" class="link" onclick={() => rows.push({ id: next++, when: '', use: 'group' })}>+ Add a rule</button>
{/if}

<style>
	.rules {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	.rule {
		display: grid;
		grid-template-columns: 1.25rem minmax(0, 1fr) auto;
		gap: 0.5rem;
		align-items: start;
		padding: 0.55rem 0.6rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
	}
	.rule.last {
		grid-template-columns: 1.25rem minmax(0, 1fr);
		align-items: center;
		border-style: dashed;
		background: transparent;
	}
	.n {
		color: var(--ink-2);
		font-weight: 650;
		font-size: 0.8125rem;
		padding-top: 0.45rem;
	}
	.rule.last .n {
		padding-top: 0;
	}
	.body {
		display: grid;
		gap: 0.5rem;
		min-width: 0;
	}
	.use {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}
	.use span {
		color: var(--ink-2);
		font-size: 0.875rem;
	}
	.use .input {
		min-width: 0;
		max-width: 100%;
		flex: 1 1 16rem;
	}
	.order {
		display: flex;
		gap: 0.15rem;
	}
	.link {
		justify-self: start;
		margin-top: 0.5rem;
		background: none;
		border: 0;
		padding: 0;
		color: var(--blue);
		font-weight: 600;
		font-size: 0.875rem;
		cursor: pointer;
	}
	@media (max-width: 40rem) {
		.rule,
		.rule.last {
			grid-template-columns: minmax(0, 1fr);
		}
		.n {
			display: none;
		}
	}
</style>
