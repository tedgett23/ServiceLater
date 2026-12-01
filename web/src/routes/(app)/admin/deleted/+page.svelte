<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import JsonTree from '$lib/builder/JsonTree.svelte';
	import { when } from '$lib/format';
	import { lifecycle } from '$lib/lifecycle.svelte';

	/** A record deleted for good: what it was, who deleted it and when (GET /record-deletions). */
	interface Deletion {
		id: number;
		record_id: string;
		type: string;
		reference: string;
		title: string;
		record: Record<string, unknown>;
		deleted_at: string;
		deleted_by: string | null;
		deleted_by_name: string;
	}

	let items = $state<Deletion[]>([]);
	let more = $state(false);
	let loading = $state(true);
	let error = $state('');
	let open = $state<number | null>(null);

	async function load(next = false) {
		loading = true;
		try {
			const res = await api<{ items: Deletion[]; has_more: boolean }>(`/api/v1/record-deletions?limit=50&offset=${next ? items.length : 0}`);
			items = next ? [...items, ...res.items] : res.items;
			more = res.has_more;
			error = '';
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load deleted records';
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		void lifecycle.ensure();
		void load();
	});
</script>

<svelte:head><title>Deleted records – ServiceLater</title></svelte:head>

<div class="page">
	<h1>Deleted records</h1>
	<p class="lede">
		Records deleted for good, newest first: who deleted them, when, and each record as it was. Their comments, files and
		history went with them. You see the types you may delete.
	</p>
	{#if error}
		<p class="msg" role="alert">{error}</p>
	{:else if !loading && !items.length}
		<p class="msg">Nothing has been deleted.</p>
	{/if}
	{#if items.length}
		<table>
			<thead>
				<tr><th scope="col">Record</th><th scope="col">Title</th><th scope="col">Deleted by</th><th scope="col">When</th><th scope="col"><span class="sr-only">As it was</span></th></tr>
			</thead>
			<tbody>
				{#each items as d (d.id)}
					<tr>
						<td><span class="ref">{d.reference}</span> <span class="kind">{lifecycle.typeLabel(d.type)}</span></td>
						<td>{d.title}</td>
						<td>{d.deleted_by_name || 'An app or the system'}</td>
						<td><time datetime={d.deleted_at}>{when(d.deleted_at)}</time></td>
						<td><button class="btn" aria-expanded={open === d.id} onclick={() => (open = open === d.id ? null : d.id)}>{open === d.id ? 'Hide' : 'As it was'}</button></td>
					</tr>
					{#if open === d.id}
						<tr class="was"><td colspan="5"><JsonTree value={d.record} path="" /></td></tr>
					{/if}
				{/each}
			</tbody>
		</table>
	{/if}
	{#if more && !loading}<button class="btn more" onclick={() => load(true)}>Show more</button>{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	.lede,
	.msg {
		color: var(--ink-2);
		margin: 0.25rem 0 1rem;
		max-width: 48rem;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.875rem;
	}
	th {
		text-align: left;
		color: var(--ink-2);
		font-weight: 600;
		padding: 0.4rem 0.5rem;
		border-bottom: 1px solid var(--rule);
	}
	td {
		padding: 0.5rem;
		border-bottom: 1px solid var(--rule);
		vertical-align: top;
	}
	.ref {
		font-family: var(--font-mono);
		font-weight: 600;
	}
	.kind {
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.was td {
		background: var(--surface);
	}
	.more {
		margin-top: 0.75rem;
	}
</style>
