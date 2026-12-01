<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { age } from '$lib/format';
	import { runFinished, type WorkflowRun } from '$lib/types';
	import RunView from './RunView.svelte';

	/**
	 * A workflow's Runs tab: its newest runs on the left, the one picked beside them on the canvas. The pick is in the
	 * address (?run=), so a run can be linked to; it opens on the newest. tick changes when one of its runs moves.
	 */
	let { app, name, runId = null, tick = 0, onpick }: { app: string; name: string; runId?: string | null; tick?: number; onpick: (id: string) => void } = $props();

	type Filter = '' | 'failed' | 'waiting' | 'done';
	let filter = $state<Filter>('');
	let runs = $state<WorkflowRun[]>([]);
	let loading = $state(true);
	let error = $state('');
	async function load() {
		try {
			const qs = new URLSearchParams({ app, workflow: name, limit: '50' });
			if (filter) qs.set('status', filter);
			runs = (await api<{ items: WorkflowRun[] }>(`/api/v1/workflow-runs?${qs}`)).items;
			error = '';
			if (!runId && runs[0]) onpick(runs[0].id);
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the runs';
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		const t = setInterval(() => runs.some((r) => !runFinished(r.status)) && void load(), 5000);
		return () => clearInterval(t);
	});
	$effect(() => {
		void tick;
		void filter;
		void load();
	});
	const label = (r: WorkflowRun) =>
		r.status === 'failed' ? 'Failed' : r.status === 'done' ? 'Done' : r.status === 'cancelled' ? 'Cancelled' : r.status === 'waiting' ? 'Waiting' : 'Running';
</script>

<div class="runs">
	<aside aria-label="Runs of {name}">
		<div class="filters" role="group" aria-label="Show">
			{#each [['', 'All'], ['failed', 'Failed'], ['waiting', 'Waiting'], ['done', 'Done']] as [id, text] (id)}
				<button aria-pressed={filter === id} onclick={() => (filter = id as Filter)}>{text}</button>
			{/each}
		</div>
		{#if error}<p class="msg" role="alert">{error}</p>{/if}
		{#if !loading && !runs.length}<p class="msg">{filter ? `No ${filter} runs.` : 'It has not run yet.'}</p>{/if}
		<ul>
			{#each runs as r (r.id)}
				<li>
					<a href="?view=runs&run={r.id}" class="run {r.status}" aria-current={r.id === runId ? 'true' : undefined} onclick={(e) => (e.preventDefault(), onpick(r.id))}>
						<span class="dot" aria-hidden="true"></span>
						<span class="what">{label(r)}{r.iteration > 0 ? ` · pass ${r.iteration + 1}` : ''}</span>
						<time datetime={r.created_at}>{age(r.created_at)}</time>
						<span class="sub">{#if r.reference}<span class="ref">{r.reference}</span>{/if}{r.status === 'failed' ? r.error : !runFinished(r.status) ? `at ${r.current_step}` : `${r.steps_run} steps`}</span>
					</a>
				</li>
			{/each}
		</ul>
	</aside>
	<div class="view">
		{#if runId}
			{#key runId}<RunView id={runId} />{/key}
		{:else if !loading}
			<p class="msg">Pick a run.</p>
		{/if}
	</div>
</div>

<style>
	.runs {
		flex: 1 1 auto;
		min-height: 30rem;
		display: grid;
		grid-template-columns: 18rem minmax(0, 1fr);
		gap: 1rem;
	}
	aside {
		min-height: 0;
		display: flex;
		flex-direction: column;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		overflow: hidden;
	}
	.filters {
		display: flex;
		gap: 0.2rem;
		padding: 0.5rem;
		border-bottom: 1px solid var(--rule);
	}
	.filters button {
		padding: 0.2rem 0.55rem;
		border: 0;
		border-radius: var(--radius);
		background: none;
		color: var(--ink-2);
		font-size: 0.8rem;
		font-weight: 600;
		cursor: pointer;
	}
	.filters button[aria-pressed='true'] {
		background: var(--blue-soft);
		color: var(--blue);
	}
	ul {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.run {
		display: grid;
		grid-template-columns: 0.8rem minmax(0, 1fr) auto;
		gap: 0.1rem 0.5rem;
		align-items: baseline;
		padding: 0.6rem 0.75rem;
		border-bottom: 1px solid var(--rule);
		color: var(--ink);
		text-decoration: none;
		font-size: 0.85rem;
	}
	.run:hover {
		background: var(--hover);
	}
	.run[aria-current='true'] {
		background: var(--blue-soft);
		box-shadow: inset 3px 0 0 var(--blue);
	}
	.dot {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
		background: var(--green);
	}
	.run.failed .dot {
		background: var(--red);
	}
	.run.cancelled .dot {
		background: var(--ink-2);
	}
	.run.queued .dot,
	.run.running .dot,
	.run.waiting .dot {
		background: var(--marker);
		box-shadow: 0 0 0 3px var(--marker-soft);
	}
	.what {
		font-weight: 600;
	}
	time {
		color: var(--ink-2);
		font-size: 0.78rem;
	}
	.sub {
		grid-column: 2 / -1;
		color: var(--ink-2);
		font-size: 0.78rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.run.failed .sub {
		color: var(--red);
	}
	.ref {
		font-family: var(--font-mono);
		font-weight: 600;
		color: var(--ink);
		margin-right: 0.45rem;
	}
	.view {
		min-width: 0;
		min-height: 0;
		display: flex;
		flex-direction: column;
	}
	.msg {
		padding: 0.75rem;
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	@media (max-width: 62rem) {
		.runs {
			grid-template-columns: minmax(0, 1fr);
		}
		aside {
			max-height: 16rem;
		}
	}
</style>
