<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import RunStatus from '$lib/components/RunStatus.svelte';
	import { when } from '$lib/format';
	import { runFinished, type RunStep, type WorkflowRun } from '$lib/types';
	import JsonTree from './JsonTree.svelte';
	import RunCanvas from './RunCanvas.svelte';
	import StepIcon from './StepIcon.svelte';
	import { stepKind } from './kinds';
	import type { StepVisit } from './workflow';

	/**
	 * One run: what it is and how it stands, the path it took on the canvas, and below it, by tab, the step picked on
	 * the canvas (what came in and went out, visit by visit or pass by pass), every step in order, the variables now and
	 * the runs it started. It follows the run until it finishes. heading shows the workflow's name over it (the run
	 * page); in a workflow's Runs tab the page has its own.
	 */
	let { id, heading = false, onloaded }: { id: string; heading?: boolean; onloaded?: (r: WorkflowRun) => void } = $props();

	let run = $state<WorkflowRun | null>(null);
	let error = $state('');
	let cancelling = $state(false);
	type Tab = 'step' | 'steps' | 'vars' | 'children';
	let tab = $state<Tab>('steps');
	let picked = $state<string | null>(null);

	async function load() {
		try {
			const r = await api<WorkflowRun>(`/api/v1/workflow-runs/${id}`);
			const first = !run;
			run = r;
			error = '';
			onloaded?.(r);
			// A failed run opens on the step that failed.
			if (first && r.status === 'failed') pick(r.current_step);
		} catch (e) {
			if (!run) error = e instanceof ApiError && e.status === 404 ? 'That run does not exist.' : 'Could not load this run.';
		}
	}
	onMount(() => {
		void load();
		const t = setInterval(() => run && !runFinished(run.status) && void load(), 2000);
		return () => clearInterval(t);
	});

	async function cancel() {
		if (!run) return;
		cancelling = true;
		try {
			run = { ...run, ...(await api<WorkflowRun>(`/api/v1/workflow-runs/${run.id}/cancel`, { method: 'POST' })) };
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not cancel this run';
		} finally {
			cancelling = false;
		}
	}

	/** Each step the run took with the pass it was in, counted back from the pass the run is on (only the newest steps
	 * may be loaded). */
	const taken = $derived.by(() => {
		const list = run?.steps ?? [];
		let pass = (run?.iteration ?? 0) + 1;
		const out: (RunStep & { pass: number })[] = new Array(list.length);
		for (let i = list.length - 1; i >= 0; i--) {
			if (list[i].type === 'repeat') pass--;
			out[i] = { ...list[i], pass: Math.max(pass, 1) };
		}
		return out;
	});
	const repeats = $derived((run?.iteration ?? 0) > 0);

	function standing(stepId: string) {
		if (!run) return { visits: 0, state: 'pending' as const };
		const visits = (run.steps ?? []).filter((s) => s.step_id === stepId);
		const last = visits.at(-1);
		if (last?.outcome === 'failed') return { visits: visits.length, state: 'failed' as const };
		if (!runFinished(run.status) && run.current_step === stepId) return { visits: visits.length, state: 'current' as const };
		return { visits: visits.length, state: visits.length ? ('visited' as const) : ('pending' as const) };
	}

	// ---- the step picked on the canvas ----

	const visits = $derived(picked ? taken.filter((s) => s.step_id === picked) : []);
	let seq = $state<number | null>(null);
	let visit = $state<StepVisit | null>(null);
	let visitError = $state('');
	function pick(stepId: string) {
		picked = stepId;
		tab = 'step';
		const v = untrack(() => taken.filter((s) => s.step_id === stepId));
		void show(v.at(-1)?.seq ?? null);
	}
	async function show(n: number | null) {
		seq = n;
		visit = null;
		visitError = '';
		if (n === null) return;
		try {
			visit = await api<StepVisit>(`/api/v1/workflow-runs/${id}/steps/${n}`);
		} catch (e) {
			visitError = e instanceof Error ? e.message : 'Could not load this step';
		}
	}
	const definition = $derived(run?.definition ?? null);
	const pickedStep = $derived(definition?.steps.find((s) => s.id === picked) ?? null);
	const outcome = (o: string) => (o === 'ok' ? 'Done' : o === 'waiting' ? 'Went to sleep' : o === 'timeout' ? 'Timed out' : 'Failed');
	function summary(detail: Record<string, unknown>) {
		return Object.entries(detail ?? {})
			.map(([k, v]) => `${k.replaceAll('_', ' ')}: ${typeof v === 'object' ? JSON.stringify(v) : v}`)
			.join(' · ');
	}
	function took(r: WorkflowRun) {
		const end = r.finished_at ? new Date(r.finished_at).getTime() : Date.now();
		const ms = end - new Date(r.created_at).getTime();
		return ms < 1000 ? `${ms} ms` : ms < 120_000 ? `${(ms / 1000).toFixed(1)} s` : `${Math.round(ms / 60_000)} min`;
	}
</script>

{#if error && !run}
	<p class="msg" role="alert">{error}</p>
{:else if run}
	<div class="run">
		<header>
			{#if heading}
				<h1><a href="/workflows/{run.app}/{run.workflow}">{run.workflow}</a></h1>
			{/if}
			<div class="meta">
				<RunStatus status={run.status} />
				{#if run.reference}<a class="ref" href="/tickets/{run.reference}">{run.reference}</a>{/if}
				{#if repeats}<span>{run.iteration + 1} passes</span>{/if}
				<span>{run.steps_run} {run.steps_run === 1 ? 'step' : 'steps'}</span>
				<span>{took(run)}</span>
				<span>Started {when(run.created_at)}</span>
				{#if run.finished_at}<span>Finished {when(run.finished_at)}</span>{/if}
				<span>{run.app} {run.app_version}</span>
				{#if run.parent_id}<span>Started by a step of <a href="/runs/{run.parent_id}">another run</a></span>{/if}
				{#if run.status === 'waiting' && run.wake_at}<span>Checks again {when(run.wake_at)}</span>{/if}
			</div>
			{#if !runFinished(run.status)}
				<button class="btn" onclick={cancel} disabled={cancelling}>Cancel this run</button>
			{/if}
		</header>
		{#if error}<p class="msg" role="alert">{error}</p>{/if}
		{#if run.status === 'failed'}
			<p class="failure" role="alert"><strong>It stopped at {run.current_step}.</strong> {run.error}</p>
		{/if}

		<div class="stage">
			{#if definition}
				<RunCanvas {definition} taken={run.steps ?? []} {standing} selected={picked} onselect={pick} />
			{/if}
		</div>

		<section class="panel" aria-label="This run">
			<div class="tabs" role="tablist" aria-label="Show">
				{#if picked}<button role="tab" aria-selected={tab === 'step'} onclick={() => (tab = 'step')}>{picked}</button>{/if}
				<button role="tab" aria-selected={tab === 'steps'} onclick={() => (tab = 'steps')}>What happened</button>
				<button role="tab" aria-selected={tab === 'vars'} onclick={() => (tab = 'vars')}>Variables</button>
				{#if run.children?.length}<button role="tab" aria-selected={tab === 'children'} onclick={() => (tab = 'children')}>Runs it started · {run.children.length}</button>{/if}
				{#if !picked}<span class="tip">Click a step to see what it worked with.</span>{/if}
			</div>
			<div class="body">
				{#if tab === 'step' && picked}
					<div class="stephead">
						{#if pickedStep}<span class="tile" style="--k: var(--kind-{stepKind(pickedStep.type)}); --k-soft: var(--kind-{stepKind(pickedStep.type)}-soft)"><StepIcon type={pickedStep.type} size={16} /></span>{/if}
						<strong>{picked}</strong>
						{#if visit}<span class="chip {visit.outcome}">{outcome(visit.outcome)}</span><span class="hint">{visit.duration_ms} ms · {when(visit.at)}</span>{/if}
						{#if visits.length > 1}
							<div class="visits" role="group" aria-label="Visit">
								{#each visits.slice(-12) as v, i (v.seq)}
									<button aria-pressed={seq === v.seq} onclick={() => show(v.seq)}>{repeats ? `Pass ${v.pass}` : `Visit ${visits.length - Math.min(visits.length, 12) + i + 1}`}</button>
								{/each}
							</div>
						{/if}
					</div>
					{#if !visits.length}
						<p class="hint">This run never reached {picked}{(run.steps?.length ?? 0) < run.steps_run ? ' in the steps shown' : ''}.</p>
					{:else if visitError}
						<p class="msg" role="alert">{visitError}</p>
					{:else if visit}
						{#if visit.error}<p class="failure">{visit.error}</p>{/if}
						{#if !visit.recorded}
							<p class="hint">{summary(visit.detail)}</p>
							<p class="hint">This run is older than step data: what it saw is not kept.</p>
						{:else}
							<div class="io">
								<div>
									<h3>Coming in</h3>
									<JsonTree value={visit.in} path="vars" />
								</div>
								<div>
									<h3>Going out</h3>
									{#if Object.keys(visit.out).length}<JsonTree value={visit.out} path="vars" />{:else}<p class="hint">It changed no variables.</p>{/if}
									{#if Object.keys(visit.detail ?? {}).length}
										<h3 class="sub">What it did</h3>
										<JsonTree value={visit.detail} path="" open={0} />
									{/if}
								</div>
							</div>
						{/if}
					{:else}
						<p class="hint">Loading…</p>
					{/if}
				{:else if tab === 'steps'}
					{#if !run.steps?.length}
						<p class="hint">Nothing yet. The run is waiting for a worker.</p>
					{:else}
						{#if run.steps.length < run.steps_run}<p class="hint">The last {run.steps.length} of {run.steps_run} steps.</p>{/if}
						<table>
							<thead>
								<tr><th scope="col">#</th>{#if repeats}<th scope="col">Pass</th>{/if}<th scope="col">Step</th><th scope="col">Result</th><th scope="col">Detail</th><th scope="col">Took</th><th scope="col">When</th></tr>
							</thead>
							<tbody>
								{#each taken as s (s.seq)}
									<tr class={s.outcome} class:on={s.step_id === picked && s.seq === seq}>
										<td>{s.seq}</td>
										{#if repeats}<td>{s.pass}</td>{/if}
										<td><button class="steplink" onclick={() => ((picked = s.step_id), (tab = 'step'), show(s.seq))}>{s.step_id}</button> <span class="type">{s.type}</span></td>
										<td>{outcome(s.outcome)}</td>
										<td class="detail">{s.error || summary(s.detail)}</td>
										<td>{s.duration_ms} ms</td>
										<td><time datetime={s.at}>{when(s.at)}</time></td>
									</tr>
								{/each}
							</tbody>
						</table>
					{/if}
				{:else if tab === 'vars'}
					{#if run.vars && Object.keys(run.vars).length}
						<dl class="vars">
							{#each Object.entries(run.vars) as [k, v] (k)}
								<dt>{k}</dt>
								<dd>{typeof v === 'object' ? JSON.stringify(v) : v}</dd>
							{/each}
						</dl>
					{:else}
						<p class="hint">No variables.</p>
					{/if}
				{:else if tab === 'children' && run.children?.length}
					<section aria-label="Runs it started">
						<ul class="children">
							{#each run.children as c (c.id)}
								<li>
									<a href="/runs/{c.id}">{c.workflow}</a>
									<span class="type">{c.step}{run.children.filter((x) => x.step === c.step).length > 1 ? ` #${c.index + 1}` : ''}</span>
									<RunStatus status={c.status} />
								</li>
							{/each}
						</ul>
					</section>
				{/if}
			</div>
		</section>
	</div>
{/if}

<style>
	.run {
		flex: 1;
		min-height: 0;
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
	}
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 1rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	h1 a {
		color: inherit;
		text-decoration: none;
	}
	h1 a:hover {
		text-decoration: underline;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem 1rem;
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	header .btn {
		margin-left: auto;
	}
	.ref {
		font-family: var(--font-mono);
		font-weight: 600;
	}
	.failure {
		padding: 0.55rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
		font-size: 0.9rem;
	}
	.failure strong {
		color: var(--red);
	}
	.msg {
		color: var(--ink-2);
	}
	.stage {
		flex: 1 1 18rem;
		min-height: 16rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		overflow: hidden;
	}
	.panel {
		flex: 0 0 auto;
		height: clamp(15rem, 36vh, 26rem);
		display: flex;
		flex-direction: column;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		overflow: hidden;
	}
	.tabs {
		flex: none;
		display: flex;
		align-items: center;
		gap: 0.15rem;
		padding: 0 0.6rem;
		border-bottom: 1px solid var(--rule);
		overflow-x: auto;
	}
	.tabs button {
		height: 2.4rem;
		padding: 0 0.7rem;
		border: 0;
		border-bottom: 2px solid transparent;
		background: none;
		color: var(--ink-2);
		font-weight: 600;
		font-size: 0.85rem;
		white-space: nowrap;
		cursor: pointer;
	}
	.tabs button[aria-selected='true'] {
		color: var(--ink);
		border-bottom-color: var(--blue);
	}
	.tip {
		margin-left: auto;
		font-size: 0.8rem;
		color: var(--ink-2);
		white-space: nowrap;
	}
	.body {
		flex: 1;
		min-height: 0;
		overflow: auto;
		padding: 0.75rem 1rem;
	}
	.stephead {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 0.75rem;
		margin-bottom: 0.6rem;
	}
	.tile {
		width: 1.75rem;
		height: 1.75rem;
		border-radius: 7px;
		display: grid;
		place-items: center;
		background: var(--k-soft);
		color: var(--k);
	}
	.visits {
		display: flex;
		flex-wrap: wrap;
		gap: 0.25rem;
		margin-left: auto;
	}
	.visits button {
		padding: 0.15rem 0.55rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink-2);
		font-size: 0.78rem;
		cursor: pointer;
	}
	.visits button[aria-pressed='true'] {
		background: var(--blue-soft);
		color: var(--blue);
		border-color: color-mix(in srgb, var(--blue) 40%, var(--rule));
	}
	.chip {
		padding: 0.1rem 0.5rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 650;
		background: color-mix(in srgb, var(--green) 15%, transparent);
		color: var(--green);
	}
	.chip.failed,
	.chip.timeout {
		background: color-mix(in srgb, var(--red) 15%, transparent);
		color: var(--red);
	}
	.chip.waiting {
		background: var(--marker-soft);
		color: var(--marker-ink);
	}
	.io {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 1.25rem;
	}
	.io > div {
		min-width: 0;
	}
	h3 {
		font-size: 0.75rem;
		font-weight: 700;
		color: var(--ink-2);
		margin-bottom: 0.3rem;
	}
	h3.sub {
		margin-top: 0.8rem;
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.85rem;
	}
	th {
		text-align: left;
		font-weight: 600;
		color: var(--ink-2);
		padding: 0.35rem 0.5rem;
		border-bottom: 1px solid var(--rule);
		white-space: nowrap;
	}
	td {
		padding: 0.35rem 0.5rem;
		border-bottom: 1px solid var(--rule);
		vertical-align: top;
	}
	td.detail {
		max-width: 40rem;
		overflow-wrap: anywhere;
		color: var(--ink-2);
	}
	tr.failed td {
		color: var(--red);
	}
	tr.on td {
		background: var(--blue-soft);
	}
	.steplink {
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		font-weight: 600;
		color: var(--blue);
		cursor: pointer;
	}
	.type {
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.vars {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		gap: 0.3rem 1rem;
		font: 0.8rem/1.5 var(--font-mono);
	}
	.vars dt {
		color: var(--ink-2);
	}
	.vars dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.children {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.35rem;
	}
	.children li {
		display: flex;
		gap: 0.6rem;
		align-items: center;
	}
	@media (max-width: 48rem) {
		.io {
			grid-template-columns: minmax(0, 1fr);
		}
		.panel {
			height: auto;
			max-height: 70vh;
		}
	}
</style>
