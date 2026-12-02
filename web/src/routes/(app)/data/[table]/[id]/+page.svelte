<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import FieldInput from '$lib/components/FieldInput.svelte';
	import { display } from '$lib/fields';
	import { when } from '$lib/format';
	import { fieldsOf, getTable, rowsPath, type RowChange, type TableDef, type TableRow } from '$lib/tables';
	import type { FieldValue } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	/** One row of a table (or a new one at /data/<table>/new): its fields, saved together, and its history. */
	const name = $derived(page.params.table ?? '');
	const id = $derived(page.params.id ?? '');
	const isNew = $derived(id === 'new');

	let table = $state<TableDef | null>(null);
	let row = $state<TableRow | null>(null);
	let values = $state<Record<string, FieldValue | null>>({});
	let history = $state<RowChange[]>([]);
	let historyLabels = $state<Record<string, string>>({});
	let error = $state('');
	let saving = $state(false);
	let confirming = $state(false);

	const fields = $derived(table ? fieldsOf(table) : []);
	const dirty = $derived(fields.some((f) => (values[f.name] ?? null) !== (row?.fields[f.name] ?? null)));

	async function loadHistory(rowId: string) {
		const h = await api<{ items: RowChange[]; ref_labels?: Record<string, string> }>(`${rowsPath(name)}/${rowId}/history`);
		history = h.items;
		historyLabels = h.ref_labels ?? {};
	}

	async function load() {
		table = await getTable(name);
		if (isNew) {
			values = {};
			return;
		}
		row = await api<TableRow>(`${rowsPath(name)}/${id}`);
		values = { ...row.fields };
		await loadHistory(id);
	}
	onMount(() => {
		load().catch((e) => (error = e instanceof Error ? e.message : 'Could not load it'));
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			if (isNew) {
				const made = await api<TableRow>(rowsPath(name), { method: 'POST', body: { fields: values } });
				ui.announce = `${made.display} added`;
				await goto(`/data/${name}/${made.id}`, { replaceState: true });
				row = made;
				values = { ...made.fields };
				await loadHistory(made.id);
				return;
			}
			const changes: Record<string, FieldValue | null> = {};
			for (const f of fields) if ((values[f.name] ?? null) !== (row?.fields[f.name] ?? null)) changes[f.name] = values[f.name] ?? null;
			row = await api<TableRow>(`${rowsPath(name)}/${id}`, { method: 'PATCH', body: { fields: changes } });
			values = { ...row.fields };
			await loadHistory(id);
			ui.announce = `${row.display} saved`;
		} catch (err) {
			error = err instanceof Error ? err.message : 'It did not save';
		} finally {
			saving = false;
		}
	}

	async function remove() {
		try {
			await api(`${rowsPath(name)}/${id}`, { method: 'DELETE' });
			ui.announce = `${row?.display} deleted`;
			await goto(`/data/${name}`);
		} catch (err) {
			error = err instanceof Error ? err.message : 'It was not deleted';
		}
	}

	const labelOf = (field?: string) => {
		const n = (field ?? '').replace(/^fields\./, '');
		return fields.find((f) => f.name === n)?.label ?? (n === 'display' ? 'Name' : n);
	};
	const text = (field: string | undefined, v: unknown) => {
		if (v === null || v === undefined || v === '') return 'nothing';
		const f = fields.find((x) => x.name === (field ?? '').replace(/^fields\./, ''));
		return f ? display(f, v as FieldValue, historyLabels) || String(v) : String(v);
	};
</script>

<svelte:head><title>{row?.display ?? (isNew ? `New ${table?.label.toLowerCase() ?? ''}` : '')} – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/data">Data</a></li>
			<li><a href="/data/{name}">{table?.plural ?? name}</a></li>
			<li aria-current="page">{isNew ? 'New' : (row?.display ?? '')}</li>
		</ol>
	</nav>
	{#if table}
		<h1>{isNew ? `New ${table.label.toLowerCase()}` : row?.display}</h1>
		{#if row}<p class="lede">Last changed {when(row.updated_at)}.</p>{/if}
		{#if error}<p class="error" role="alert">{error}</p>{/if}
		<form class="form" aria-label={table.label} onsubmit={save}>
			<fieldset disabled={!table.can_write || saving}>
				{#each fields as f (f.name)}
					<div class="field">
						<label for="row-{f.name}">{f.label}{#if f.required}<span class="req" aria-hidden="true"> *</span>{/if}</label>
						<FieldInput field={f} value={values[f.name] ?? null} id="row-{f.name}" live labels={row?.ref_labels} onchange={(v) => (values[f.name] = v)} />
						{#if f.help}<small class="help">{f.help}</small>{/if}
					</div>
				{/each}
			</fieldset>
			{#if table.can_write}
				<div class="buttons">
					<button class="btn primary" disabled={saving || (!isNew && !dirty)}>{saving ? 'Saving…' : isNew ? 'Add' : 'Save'}</button>
					{#if !isNew}
						{#if confirming}
							<button type="button" class="btn danger" onclick={remove}>Delete {row?.display}</button>
							<button type="button" class="btn" onclick={() => (confirming = false)}>Keep it</button>
						{:else}
							<button type="button" class="btn" onclick={() => (confirming = true)}>Delete</button>
						{/if}
					{/if}
				</div>
			{/if}
		</form>

		{#if history.length}
			<section class="history" aria-labelledby="history-h">
				<h2 id="history-h">History</h2>
				<ol>
					{#each [...history].reverse() as h, i (i)}
						<li>
							<span class="who">{h.actor || 'The system'}</span>
							{#if h.action === 'created'}added it{:else if h.action === 'deleted'}deleted it{:else}changed {labelOf(h.field)} from {text(h.field, h.old)} to {text(h.field, h.new)}{/if}
							<time datetime={h.at}>{when(h.at)}</time>
						</li>
					{/each}
				</ol>
			</section>
		{/if}
	{:else if error}
		<p class="error" role="alert">{error}</p>
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 48rem;
	}
	.crumbs ol {
		display: flex;
		gap: 0.4rem;
		list-style: none;
		margin: 0 0 0.5rem;
		padding: 0;
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	.crumbs li + li::before {
		content: '/';
		margin-right: 0.4rem;
	}
	.crumbs a {
		color: var(--ink-2);
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
	.form fieldset {
		margin: 0;
		padding: 0;
		border: 0;
		display: grid;
		gap: 0.9rem;
	}
	.req {
		color: var(--red);
	}
	.help {
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		margin-top: 1rem;
	}
	.danger {
		color: var(--red);
	}
	.history {
		margin-top: 2rem;
		border-top: 1px solid var(--rule);
		padding-top: 1rem;
	}
	h2 {
		font: 650 1rem/1.3 var(--font-display);
		margin-bottom: 0.5rem;
	}
	.history ol {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
		font-size: 0.9rem;
	}
	.who {
		font-weight: 650;
	}
	time {
		display: block;
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.error {
		padding: 0.5rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
	}
</style>
