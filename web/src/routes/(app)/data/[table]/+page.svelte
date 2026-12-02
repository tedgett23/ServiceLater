<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, download } from '$lib/api';
	import { display } from '$lib/fields';
	import { fieldsOf, getTable, rowsPath, type TableDef, type TableRow } from '$lib/tables';

	/** A table's rows: its naming field and up to three more as columns, searchable by name. */
	const name = $derived(page.params.table ?? '');
	let table = $state<TableDef | null>(null);
	let rows = $state<TableRow[]>([]);
	let total = $state(0);
	let more = $state(false);
	let search = $state('');
	let loading = $state(true);
	let error = $state('');
	let labels = $state<Record<string, string>>({});
	const pageSize = 50;
	let timer: ReturnType<typeof setTimeout>;

	const columns = $derived(table ? fieldsOf(table).filter((f) => f.name !== table!.display).slice(0, 3) : []);

	async function load(append = false) {
		try {
			const q = new URLSearchParams({ limit: String(pageSize), offset: String(append ? rows.length : 0) });
			if (search.trim()) q.set('q', search.trim());
			const r = await api<{ items: TableRow[]; total: number; has_more: boolean; ref_labels?: Record<string, string> }>(`${rowsPath(name)}?${q}`);
			rows = append ? [...rows, ...r.items] : r.items;
			labels = append ? { ...labels, ...r.ref_labels } : (r.ref_labels ?? {});
			total = r.total;
			more = r.has_more;
			error = '';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the rows';
		} finally {
			loading = false;
		}
	}
	function later() {
		clearTimeout(timer);
		timer = setTimeout(() => void load(), 200);
	}
	onMount(async () => {
		try {
			table = await getTable(name);
			await load();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the table';
			loading = false;
		}
	});
</script>

<svelte:head><title>{table?.plural ?? 'Data'} – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/data">Data</a></li>
			<li aria-current="page">{table?.plural ?? name}</li>
		</ol>
	</nav>
	{#if table}
		<div class="top">
			<div>
				<h1>{table.plural}</h1>
				<p class="lede">{table.description || `Reference data from ${table.app}.`} {total} in all.</p>
			</div>
			<div class="actions">
				<button type="button" class="btn" onclick={() => download(`/api/v1/tables/${name}/csv`, `${name}.csv`)}>Export</button>
				{#if table.can_write}
					<a class="btn" href="/data/{name}/import">Import</a>
					<a class="btn primary" href="/data/{name}/new">New {table.label.toLowerCase()}</a>
				{/if}
			</div>
		</div>
		<div class="filters" role="search">
			<label class="field grow">
				<span>{table.fields.find((f) => f.name === table?.display)?.label ?? 'Name'}</span>
				<input type="search" bind:value={search} oninput={later} placeholder="Search" />
			</label>
		</div>
	{/if}

	{#if error}
		<p class="error" role="alert">{error}</p>
	{:else if !loading && rows.length === 0}
		<p class="msg">{search ? 'Nothing matches.' : 'None yet.'}</p>
	{/if}

	{#if table && rows.length}
		<table class="rows" aria-label={table.plural}>
			<thead>
				<tr>
					<th>{table.fields.find((f) => f.name === table?.display)?.label}</th>
					{#each columns as c (c.name)}<th>{c.label}</th>{/each}
				</tr>
			</thead>
			<tbody>
				{#each rows as r (r.id)}
					<tr>
						<td><a href="/data/{name}/{r.id}">{r.display}</a></td>
						{#each columns as c (c.name)}<td>{display(c, r.fields[c.name] ?? null, labels)}</td>{/each}
					</tr>
				{/each}
			</tbody>
		</table>
	{/if}
	{#if more}<button class="btn" onclick={() => void load(true)}>Show more</button>{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 64rem;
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
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		justify-content: space-between;
		gap: 0.75rem 1rem;
	}
	.top > div:first-child {
		flex: 1 1 18rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.filters {
		display: flex;
		gap: 0.75rem;
		margin-bottom: 0.75rem;
	}
	.grow {
		flex: 1 1 14rem;
	}
	.rows {
		width: 100%;
		border-collapse: collapse;
		margin-bottom: 1rem;
	}
	.rows th {
		text-align: left;
		font-size: 0.8125rem;
		font-weight: 600;
		color: var(--ink-2);
		padding: 0.4rem 0.5rem;
		border-bottom: 1px solid var(--rule);
	}
	.rows td {
		padding: 0.55rem 0.5rem;
		border-bottom: 1px solid var(--rule);
		overflow-wrap: anywhere;
	}
	.rows td a {
		color: var(--ink);
		font-weight: 650;
	}
	.msg {
		color: var(--ink-2);
	}
	.error {
		padding: 0.5rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
	}
</style>
