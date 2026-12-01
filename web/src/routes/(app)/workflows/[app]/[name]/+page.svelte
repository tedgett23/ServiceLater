<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import WorkflowBuilder from '$lib/builder/WorkflowBuilder.svelte';
	import WorkflowRuns from '$lib/builder/WorkflowRuns.svelte';
	import RunDialog from '$lib/builder/RunDialog.svelte';
	import type { WorkflowActivity, WorkflowDef, WorkflowSave } from '$lib/builder/workflow';
	import { realtime } from '$lib/realtime.svelte';
	import { when } from '$lib/format';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { can, P } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	let { data } = $props();
	const editable = $derived(can(data.user, P.workflowsEdit));
	// Workflows are not scripts: a script's Starlark needs scripts:edit as well.
	const canScript = $derived(editable && can(data.user, P.scriptsEdit));
	const app = $derived(page.params.app!);
	const name = $derived(page.params.name!);
	const path = $derived(`/api/v1/workflows/${app}/${name}`);

	let def = $state<WorkflowDef | null>(null);
	let loadError = $state('');
	/** Bumped to start the builder again from def (after a reset). */
	let generation = $state(0);
	let builder = $state<ReturnType<typeof WorkflowBuilder>>();
	let confirmingReset = $state(false);

	// Where the workflow's runs are, live: asked for again when one of its runs starts, moves or ends.
	let activity = $state<WorkflowActivity | null>(null);
	let showActivity = $state(true);
	async function loadActivity() {
		if (!def || (!def.shipped && !def.edited)) return; // not installed yet: no runs
		try {
			activity = await api<WorkflowActivity>(`${path}/activity`);
		} catch {
			/* keep what is shown */
		}
	}
	let soon: ReturnType<typeof setTimeout> | undefined;
	function refresh() {
		clearTimeout(soon);
		soon = setTimeout(loadActivity, 300);
	}
	$effect(() => {
		void def?.name;
		void loadActivity();
	});
	$effect(() => {
		const off = realtime.on((e) => {
			if ((e.type === 'run.changed' && e.app === app && e.workflow === name) || e.type === 'resync') {
				refresh();
				runsTick++;
			}
		});
		// A safety net: a wait that ends on its own time sends nothing until the run moves.
		const tick = setInterval(loadActivity, 30_000);
		return () => {
			off();
			clearInterval(tick);
			clearTimeout(soon);
		};
	});
	let error = $state('');

	// Editor, Runs or YAML, kept in the address so a tab (and a run in it) can be linked to. The builder stays mounted
	// while another tab is shown, so unsaved changes survive a look at the runs.
	type View = 'editor' | 'runs' | 'yaml';
	const view = $derived<View>(((v) => (v === 'runs' || v === 'yaml' ? v : 'editor'))(page.url.searchParams.get('view')));
	const runId = $derived(page.url.searchParams.get('run'));
	function show(v: View, run?: string) {
		const u = new URL(page.url);
		u.searchParams.delete('run');
		if (v === 'editor') u.searchParams.delete('view');
		else u.searchParams.set('view', v);
		if (run) u.searchParams.set('run', run);
		void goto(u, { replaceState: !!run && view === 'runs', keepFocus: true, noScroll: true });
	}
	/** Bumped when one of the workflow's runs starts, moves or ends, for the Runs tab. */
	let runsTick = $state(0);
	// Running it by hand (workflows:run), once it is saved.
	const canRun = $derived(can(data.user, P.workflowsRun));
	let running = $state(false);

	async function load() {
		try {
			def = await api<WorkflowDef>(path);
		} catch (e) {
			// A new workflow (from the list's form) starts as one step that ends it.
			const type = page.url.searchParams.get('new');
			if (e instanceof ApiError && e.status === 404 && type && editable) {
				const list = await api<{ items: { app: string; name: string }[]; apps: { name: string; permissions: string[] }[] }>('/api/v1/workflows').catch(() => ({
					items: [],
					apps: []
				}));
				const perms = list.apps.find((a) => a.name === app)?.permissions ?? [];
				def = {
					app,
					name,
					record_type: type,
					start: 'done',
					steps: [{ id: 'done', type: 'end' }],
					layout: {},
					edited: false,
					shipped: false,
					layers: [],
					yaml: '',
					app_permissions: perms,
					// What its steps may name, as the app is now (saving fills in the secrets).
					app_workflows: list.items.filter((w) => w.app === app).map((w) => w.name),
					app_hosts: perms.filter((p) => p.startsWith('http:')).map((p) => p.slice(5))
				};
			} else {
				loadError = e instanceof ApiError && e.status === 404 ? 'That workflow does not exist.' : 'Could not load the workflow.';
			}
		}
		generation++;
	}
	$effect(() => {
		void path;
		void load();
		void lifecycle.ensure();
	});

	async function save(body: WorkflowSave) {
		error = '';
		try {
			def = await api<WorkflowDef>(path, { method: 'PUT', body });
			ui.announce = `${name} saved`;
			if (page.url.searchParams.has('new')) void goto(`/workflows/${app}/${name}`, { replaceState: true, keepFocus: true, noScroll: true });
			return true;
		} catch (e) {
			if (e instanceof ApiError && e.status === 422) {
				const problems = (e.body as { problems?: string[] } | undefined)?.problems;
				builder?.showProblems(problems?.length ? problems : [e.message]);
			} else {
				error = e instanceof Error ? e.message : 'The workflow did not save';
			}
			return false;
		}
	}

	async function reset() {
		error = '';
		try {
			const res = await api<WorkflowDef | undefined>(`${path}/edits`, { method: 'DELETE' });
			confirmingReset = false;
			if (!res) {
				ui.announce = `${name} removed`;
				await goto('/workflows');
				return;
			}
			def = res;
			generation++;
			ui.announce = `${name} is back to the app's version`;
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not reset it';
		}
	}
</script>

<svelte:head><title>{name} – Workflows – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/workflows">Workflows</a></li>
			<li>{page.params.app}</li>
			<li aria-current="page">{page.params.name}</li>
		</ol>
	</nav>
	{#if loadError}
		<p class="msg" role="alert">{loadError}</p>
	{:else if def}
		<div class="top">
			<div class="title">
				<h1>{def.name}</h1>
				<p class="lede">
					{def.app} · {lifecycle.typeLabel(def.record_type)} records
					{#if def.edited}
						· <span class="badge">Edited here</span>{def.edited_by ? ` by ${def.edited_by}` : ''}{def.edited_at ? `, ${when(def.edited_at)}` : ''}
					{:else if !def.shipped}
						· not saved yet
					{/if}
				</p>
			</div>
			<div class="views segmented" role="group" aria-label="View">
				<button aria-pressed={view === 'editor'} onclick={() => show('editor')}>Editor</button>
				<button aria-pressed={view === 'runs'} onclick={() => show('runs')}>Runs{activity?.in_flight.length ? ` · ${activity.in_flight.length}${activity.more ? '+' : ''} live` : ''}</button>
				<button aria-pressed={view === 'yaml'} onclick={() => show('yaml')}>YAML</button>
			</div>
			<div class="reset">
				{#if canRun && (def.shipped || def.edited)}
					<button class="btn primary run" onclick={() => (running = true)}>
						<svg viewBox="0 0 24 24" width="13" height="13" aria-hidden="true"><path d="M7 5l11 7-11 7z" fill="currentColor" /></svg>
						Run
					</button>
				{/if}
				{#if editable && def.edited}
					{#if confirmingReset}
						<button class="btn reject" onclick={reset}>{def.shipped ? "Go back to the app's version" : 'Delete this workflow'}</button>
						<button class="btn" onclick={() => (confirmingReset = false)}>Keep it</button>
					{:else}
						<button class="btn" onclick={() => (confirmingReset = true)}>{def.shipped ? 'Reset to the app’s version' : 'Delete workflow'}</button>
					{/if}
				{/if}
			</div>
		</div>
		{#if running}
			<RunDialog
				{app}
				{name}
				recordType={def.record_type}
				webhook={!!def.webhook}
				onstarted={(r) => {
					running = false;
					ui.announce = `${name} started`;
					show('runs', r.id);
				}}
				onclose={() => (running = false)}
			/>
		{/if}
		{#if !editable && view === 'editor'}<p class="hint">You can look at this workflow; changing it needs the workflows:edit permission.</p>{/if}
		{#if error}<p class="error" role="alert">{error}</p>{/if}

		<div class="tab" class:hidden={view !== 'editor'}>
			{#key generation}
				<WorkflowBuilder bind:this={builder} {def} {editable} {canScript} activity={showActivity ? activity : null} onsave={save}>
					{#snippet tools()}
						{#if activity}
							<label class="live-toggle"><input type="checkbox" bind:checked={showActivity} /> Show where its runs are</label>
						{/if}
					{/snippet}
				</WorkflowBuilder>
			{/key}
		</div>

		{#if view === 'runs'}
			<div class="tab">
				{#if def.shipped || def.edited}
					<WorkflowRuns {app} {name} {runId} tick={runsTick} onpick={(id) => show('runs', id)} />
				{:else}
					<p class="hint">Save the workflow to run it.</p>
				{/if}
			</div>
		{:else if view === 'yaml'}
			<section class="yaml" aria-label="YAML">
				{#if !def.yaml}
					<p class="hint">Save the workflow to see it as a file.</p>
				{:else if def.override}
					<h2>Your change</h2>
					<p class="hint">
						Kept in ServiceLater, apart from the app, as only what you changed, so upgrades of {def.app} still bring their
						changes to the rest. It is the app's <code>local/{def.path}</code>: <code>servicelater app export-local</code> writes
						it out for version control, and <code>import-local</code> loads it into another environment.
					</p>
					<pre>{def.override}</pre>
					<h2>The whole workflow</h2>
					<pre>{def.yaml}</pre>
				{:else}
					<p class="hint">The workflow as a file, for keeping apps in version control.</p>
					<pre>{def.yaml}</pre>
				{/if}
			</section>
		{/if}
	{/if}
</div>

<style>
	/* A column: the header, then the builder to the bottom of the window; the YAML is below, reached by scrolling. */
	.page {
		height: 100%;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		padding: 1rem 1.25rem 1.25rem;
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
	/* The name on the left, the views in the middle, resetting on the right. */
	.top {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
		align-items: center;
		gap: 0.75rem;
		margin-bottom: 0.75rem;
	}
	.title {
		min-width: 0;
	}
	.reset {
		justify-self: end;
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.run {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
	}
	.tab {
		flex: 1 1 auto;
		min-height: 0;
		display: flex;
		flex-direction: column;
	}
	.tab.hidden {
		display: none;
	}
	@media (max-width: 62rem) {
		.top {
			grid-template-columns: minmax(0, 1fr);
		}
		.views {
			justify-self: start;
		}
		.reset {
			justify-self: start;
		}
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
		overflow-wrap: anywhere;
	}
	.lede,
	.hint,
	.msg {
		color: var(--ink-2);
	}
	.hint {
		font-size: 0.875rem;
		margin-bottom: 0.5rem;
	}
	.badge {
		padding: 0.05rem 0.4rem;
		border-radius: var(--radius);
		background: var(--marker);
		color: var(--on-marker);
		font-size: 0.75rem;
		font-weight: 700;
	}
	.live-toggle {
		display: inline-flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.875rem;
		white-space: nowrap;
	}
	.reset {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.btn.reject {
		color: var(--red);
	}
	.error {
		color: var(--red);
		font-weight: 600;
		margin-bottom: 0.5rem;
	}
	.yaml {
		max-width: 72rem;
	}
	.yaml h2 {
		margin-top: 0.75rem;
		font: 650 0.9375rem/1.3 var(--font-display);
	}
	.yaml pre {
		overflow-x: auto;
		padding: 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		font-size: 0.85rem;
	}
</style>
