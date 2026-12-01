<script lang="ts">
	import { page } from '$app/state';
	import RunView from '$lib/builder/RunView.svelte';
	import type { WorkflowRun } from '$lib/types';

	let run = $state<WorkflowRun | null>(null);
</script>

<svelte:head><title>{run ? run.workflow : 'Workflow run'} – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/runs">Workflow runs</a></li>
			{#if run}<li><a href="/workflows/{run.app}/{run.workflow}?view=runs">{run.app}/{run.workflow}</a></li>{/if}
			<li aria-current="page">{page.params.id?.slice(0, 8)}</li>
		</ol>
	</nav>
	{#key page.params.id}
		<RunView id={page.params.id!} heading onloaded={(r) => (run = r)} />
	{/key}
</div>

<style>
	/* The whole pane: the header, then the canvas and the panel under it to the bottom of the window. */
	.page {
		height: 100%;
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		padding: 1rem 1.25rem 1.25rem;
		overflow-y: auto;
	}
	.crumbs ol {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
		margin: 0 0 0.6rem;
		padding: 0;
		list-style: none;
		font-size: 0.8125rem;
		color: var(--ink-2);
	}
	.crumbs li + li::before {
		content: '/';
		margin-right: 0.35rem;
		color: color-mix(in srgb, var(--ink-2) 55%, transparent);
	}
	.crumbs a {
		color: var(--ink-2);
		font-weight: 550;
		text-decoration: none;
	}
	.crumbs a:hover {
		color: var(--ink);
		text-decoration: underline;
	}
	.crumbs li:not(:first-child) {
		font-family: var(--font-mono);
		font-size: 0.75rem;
	}
</style>
