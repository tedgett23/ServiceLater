<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, ApiError, download } from '$lib/api';
	import { getTable, type TableDef } from '$lib/tables';
	import { ui } from '$lib/ui.svelte';

	/** Bringing rows in from a CSV: checked first (what it adds and changes), then applied. Rows are matched by name. */
	const name = $derived(page.params.table ?? '');
	interface Report {
		added: number;
		updated: number;
		unchanged: number;
		problems: { line: number; message: string }[];
		applied: boolean;
	}
	let table = $state<TableDef | null>(null);
	let file = $state<File | null>(null);
	let report = $state<Report | null>(null);
	let skip = $state(false);
	let busy = $state(false);
	let error = $state('');

	onMount(async () => {
		table = await getTable(name).catch(() => null);
	});

	async function send(apply: boolean) {
		if (!file) return;
		busy = true;
		error = '';
		try {
			const q = new URLSearchParams({ apply: String(apply), skip_errors: String(skip) });
			report = await api<Report>(`/api/v1/tables/${name}/csv?${q}`, { method: 'POST', body: new Blob([file], { type: 'text/csv' }) });
			if (report.applied) ui.announce = `${report.added} added, ${report.updated} changed`;
		} catch (e) {
			if (e instanceof ApiError && e.body && typeof e.body === 'object' && 'problems' in e.body) report = e.body as Report;
			error = e instanceof Error ? e.message : 'The file could not be read';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Import {table?.plural ?? ''} – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/data">Data</a></li>
			<li><a href="/data/{name}">{table?.plural ?? name}</a></li>
			<li aria-current="page">Import</li>
		</ol>
	</nav>
	<h1>Import {table?.plural.toLowerCase() ?? ''}</h1>
	<p class="lede">
		A CSV with a column per field (its name or label). Each row is matched by its {table?.fields.find((f) => f.name === table?.display)?.label.toLowerCase() ?? 'name'}:
		matched rows are changed, the rest added. Blank cells leave a field as it is; nothing is deleted.
		<button type="button" class="link" onclick={() => download(`/api/v1/tables/${name}/csv?template=true`, `${name}.csv`)}>Download a template</button>
	</p>
	<label class="field">
		<span>File</span>
		<input type="file" accept=".csv,text/csv" onchange={(e) => ((file = e.currentTarget.files?.[0] ?? null), (report = null))} />
	</label>
	<div class="buttons">
		<button class="btn" disabled={!file || busy} onclick={() => send(false)}>Check it</button>
		<label class="check"><input type="checkbox" bind:checked={skip} /> Skip rows with problems</label>
		<button class="btn primary" disabled={!file || busy || !report || report.applied} onclick={() => send(true)}>Import</button>
	</div>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
	{#if report}
		<section class="report" aria-label="What the import does">
			<p>
				{report.applied ? 'Done:' : 'It would add'}
				{report.added} new, change {report.updated}, leave {report.unchanged} as they are.
			</p>
			{#if report.problems.length}
				<ul class="problems">
					{#each report.problems as p (p.line)}<li>Line {p.line}: {p.message}</li>{/each}
				</ul>
			{/if}
		</section>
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
	.link {
		background: none;
		border: 0;
		padding: 0;
		color: var(--blue);
		font-weight: 600;
		cursor: pointer;
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
		margin: 1rem 0;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
	.report {
		padding: 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
	}
	.problems {
		color: var(--red);
		margin: 0.5rem 0 0;
		padding-left: 1.2rem;
	}
	.error {
		padding: 0.5rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
	}
</style>
