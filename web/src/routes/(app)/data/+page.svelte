<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import type { TableDef } from '$lib/tables';

	/** Every app table the reader may read: reference data such as companies. */
	let tables = $state<TableDef[] | null>(null);
	let error = $state('');
	onMount(async () => {
		try {
			tables = (await api<{ items: TableDef[] }>('/api/v1/tables')).items;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the tables';
		}
	});
</script>

<svelte:head><title>Data – ServiceLater</title></svelte:head>

<div class="page">
	<h1>Data</h1>
	<p class="lede">Reference data apps add, such as companies. Each app's table lists its rows; apps' records and rules refer to them.</p>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
	{#if tables && tables.length === 0}<p class="msg">No installed app has a table you may read.</p>{/if}
	<ul class="items" aria-label="Tables">
		{#each tables ?? [] as t (t.name)}
			<li>
				<a href="/data/{t.name}">
					<span class="name">{t.plural}</span>
					<code>{t.app}</code>
					{#if t.description}<span class="sub">{t.description}</span>{/if}
				</a>
			</li>
		{/each}
	</ul>
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 56rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
	.items {
		list-style: none;
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--rule);
	}
	.items li {
		border-bottom: 1px solid var(--rule);
	}
	.items a {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		column-gap: 1rem;
		padding: 0.7rem 0.25rem;
		color: var(--ink);
		text-decoration: none;
	}
	.items a:hover .name {
		text-decoration: underline;
	}
	.name {
		font-weight: 700;
	}
	code {
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.sub {
		grid-column: 1 / -1;
		color: var(--ink-2);
		font-size: 0.875rem;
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
