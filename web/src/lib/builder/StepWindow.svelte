<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import { when } from '$lib/format';
	import JsonTree from './JsonTree.svelte';
	import StepForm from './StepForm.svelte';
	import StepIcon from './StepIcon.svelte';
	import { stepKind } from './kinds';
	import { exitsOf, linkOf, typeInfo, type Step, type StepVisit, type WorkflowDef } from './workflow';

	/**
	 * A step opened from the canvas, over it: what came in on the left and what went out on the right, from the newest
	 * run that reached it (so expressions can be written against real data: drag a variable into a field), and its
	 * settings between them. Changes go straight to the workflow being edited, as on the canvas; Save saves them.
	 */
	let {
		def,
		step,
		steps,
		isStart,
		editable,
		canScript,
		here = [],
		dirty = false,
		saving = false,
		problems = [],
		onsave,
		onchange,
		onstart,
		ondelete,
		onopen,
		onclose
	}: {
		def: WorkflowDef;
		step: Step;
		steps: Step[];
		isStart: boolean;
		editable: boolean;
		canScript: boolean;
		/** Runs at this step now. */
		here?: { id: string; reference?: string }[];
		/** The workflow has unsaved changes; saving it is under way; what stopped the last save. */
		dirty?: boolean;
		saving?: boolean;
		problems?: string[];
		onsave?: () => void;
		onchange: (s: Step) => void;
		onstart: () => void;
		ondelete: () => void;
		/** Open another step in its place. */
		onopen: (id: string) => void;
		onclose: () => void;
	} = $props();

	const kind = $derived(stepKind(step.type));
	const info = $derived(typeInfo(step.type));
	const before = $derived(steps.filter((s) => exitsOf(s).some((e) => linkOf(s, e.key) === step.id)).map((s) => s.id));
	const after = $derived([...new Set(exitsOf(step).map((e) => linkOf(step, e.key)).filter((x): x is string => !!x))]);

	let visit = $state<StepVisit | null>(null);
	let visitState = $state<'loading' | 'none' | 'error' | 'ok'>('loading');
	// The step as saved: a renamed or new step has had no runs yet.
	// svelte-ignore state_referenced_locally
	const savedId = step.id;
	async function loadVisit() {
		visitState = 'loading';
		if (!def.shipped && !def.edited) {
			visitState = 'none';
			return;
		}
		try {
			visit = await api<StepVisit>(`/api/v1/workflows/${def.app}/${def.name}/steps/${encodeURIComponent(savedId)}/last`);
			visitState = 'ok';
		} catch (e) {
			visit = null;
			visitState = e instanceof ApiError && e.status === 404 ? 'none' : 'error';
		}
	}

	let closeBtn = $state<HTMLButtonElement>();
	onMount(() => {
		void loadVisit();
		closeBtn?.focus();
	});
	const outcome = (o: string) => (o === 'ok' ? 'Done' : o === 'waiting' ? 'Went to sleep' : o === 'timeout' ? 'Timed out' : 'Failed');
	const detailShown = $derived(visit ? Object.fromEntries(Object.entries(visit.detail ?? {}).filter(([k]) => k !== 'set')) : {});
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="scrim" role="presentation" onkeydown={(e) => e.key === 'Escape' && !e.defaultPrevented && onclose()}>
	<div class="window" role="dialog" aria-modal="true" aria-label="Step {step.id}" style="--k: var(--kind-{kind}); --k-soft: var(--kind-{kind}-soft)">
		<header>
			<button type="button" class="btn" bind:this={closeBtn} onclick={onclose}>← Canvas</button>
			<span class="tile"><StepIcon type={step.type} size={18} /></span>
			<div class="who">
				<h2>{step.id}{#if isStart}<span class="start">Start</span>{/if}</h2>
				<p>{info?.label}{before.length ? ` · after ${before.join(', ')}` : ''}</p>
			</div>
			<div class="nav">
				{#if before[0]}<button type="button" class="btn" onclick={() => onopen(before[0])} aria-label="Open the step before, {before[0]}">◀ {before[0]}</button>{/if}
				{#if after[0]}<button type="button" class="btn" onclick={() => onopen(after[0])} aria-label="Open the step after, {after[0]}">{after[0]} ▶</button>{/if}
				{#if editable && onsave}<button type="button" class="btn primary" disabled={!dirty || saving} onclick={onsave}>{saving ? 'Saving…' : 'Save'}</button>{/if}
			</div>
		</header>
		{#if problems.length}
			<div class="problems" role="alert">
				<p>It was not saved:</p>
				<ul>
					{#each problems as p, i (i)}<li>{p}</li>{/each}
				</ul>
			</div>
		{/if}
		{#if here.length}
			<p class="here">
				{here.length} {here.length === 1 ? 'run is' : 'runs are'} here now:
				{#each here.slice(0, 5) as r, i (r.id)}{i ? ', ' : ''}<a href="/runs/{r.id}">{r.reference ?? 'a run'}</a>{/each}{here.length > 5 ? '…' : ''}
			</p>
		{/if}
		<div class="cols">
			<section class="io in" aria-label="Coming in">
				<h3>Coming in</h3>
				{#if visitState === 'loading'}
					<p class="hint">Looking for a run…</p>
				{:else if visitState === 'ok' && visit && visit.recorded}
					<p class="hint">
						From <a href="/runs/{visit.run_id}">a run</a>{visit.reference ? ` on ${visit.reference}` : ''}, {when(visit.at)}{visit.pass > 1 ? `, pass ${visit.pass}` : ''}.
						Drag a variable into a field, or click it to copy.
					</p>
					<JsonTree value={visit.in} path="vars" />
				{:else if visitState === 'ok'}
					<p class="hint">The newest run here ran before steps kept their variables. The next run will show them.</p>
				{:else if visitState === 'error'}
					<p class="hint">Could not load the last run. <button type="button" class="link" onclick={loadVisit}>Try again</button></p>
				{:else}
					<p class="hint">No run has reached this step yet{step.id !== savedId ? ' under this name' : ''}. Once one does, what it worked with shows here.</p>
				{/if}
			</section>

			<section class="settings" aria-label="Settings">
				<StepForm
					{step}
					{steps}
					heading={false}
					recordType={def.record_type}
					{isStart}
					{editable}
					{canScript}
					app={def.app}
					workflowName={def.name}
					appWorkflows={def.app_workflows ?? []}
					appSecrets={def.app_secrets ?? []}
					appHosts={def.app_hosts ?? []}
					{onchange}
					{onstart}
					{ondelete}
				/>
			</section>

			<section class="io out" aria-label="Going out">
				<h3>Going out</h3>
				{#if visitState === 'ok' && visit}
					<p class="result">
						<span class="chip {visit.outcome}">{outcome(visit.outcome)}</span>
						<span class="hint">{visit.duration_ms} ms</span>
					</p>
					{#if visit.error}<p class="bad">{visit.error}</p>{/if}
					{#if visit.recorded}
						<h4>Variables it set</h4>
						{#if Object.keys(visit.out).length}
							<JsonTree value={visit.out} path="vars" />
						{:else}
							<p class="hint">None.</p>
						{/if}
					{/if}
					{#if Object.keys(detailShown).length}
						<h4>What it did</h4>
						<JsonTree value={detailShown} path="" open={0} />
					{/if}
				{:else if visitState !== 'loading'}
					<p class="hint">{info?.help}</p>
				{/if}
			</section>
		</div>
	</div>
</div>

<style>
	.scrim {
		position: fixed;
		inset: 0;
		z-index: 50;
		background: color-mix(in srgb, var(--ink) 40%, transparent);
		display: grid;
		padding: 1.5rem;
	}
	.window {
		min-height: 0;
		display: flex;
		flex-direction: column;
		border-radius: 14px;
		background: var(--surface);
		box-shadow: var(--shadow-pop);
		overflow: hidden;
	}
	header {
		flex: none;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
		padding: 0.65rem 1rem;
		border-bottom: 1px solid var(--rule);
		background: var(--raised);
	}
	.tile {
		width: 2rem;
		height: 2rem;
		border-radius: 9px;
		display: grid;
		place-items: center;
		background: var(--k-soft);
		color: var(--k);
	}
	.who {
		min-width: 0;
	}
	h2 {
		font: 650 1rem/1.3 var(--font-display);
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
	.who p {
		font-size: 0.78rem;
		color: var(--ink-2);
	}
	.start {
		padding: 0.05rem 0.4rem;
		border-radius: var(--radius);
		background: var(--blue-soft);
		color: var(--blue);
		font-size: 0.7rem;
		font-weight: 700;
	}
	.nav {
		margin-left: auto;
		display: flex;
		gap: 0.5rem;
	}
	.problems {
		flex: none;
		padding: 0.55rem 1rem;
		border-bottom: 1px solid var(--rule);
		background: var(--raised);
		box-shadow: inset 3px 0 0 var(--red);
		font-size: 0.85rem;
	}
	.problems p {
		font-weight: 700;
		color: var(--red);
	}
	.problems ul {
		margin: 0.2rem 0 0;
		padding-left: 1.2rem;
	}
	.here {
		flex: none;
		padding: 0.45rem 1rem;
		background: var(--marker-soft);
		font-size: 0.85rem;
	}
	.cols {
		flex: 1;
		min-height: 0;
		display: grid;
		grid-template-columns: minmax(16rem, 21rem) minmax(0, 1fr) minmax(16rem, 23rem);
	}
	.cols > section {
		min-height: 0;
		overflow: auto;
		padding: 0.9rem 1rem 1.25rem;
	}
	.io {
		background: var(--ground);
	}
	.in {
		border-right: 1px solid var(--rule);
	}
	.out {
		border-left: 1px solid var(--rule);
	}
	.settings {
		background: var(--surface);
		padding: 1rem 1.4rem 1.5rem !important;
	}
	h3 {
		font-size: 0.72rem;
		font-weight: 700;
		color: var(--ink-2);
		letter-spacing: 0.03em;
		text-transform: none;
		margin-bottom: 0.4rem;
	}
	h4 {
		margin: 0.8rem 0 0.25rem;
		font-size: 0.8rem;
		font-weight: 650;
	}
	.hint {
		font-size: 0.8rem;
		color: var(--ink-2);
		margin-bottom: 0.5rem;
	}
	.link {
		border: 0;
		background: none;
		padding: 0;
		color: var(--blue);
		cursor: pointer;
		font: inherit;
	}
	.result {
		display: flex;
		align-items: center;
		gap: 0.5rem;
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
	.bad {
		color: var(--red);
		font-size: 0.85rem;
		margin: 0.4rem 0;
	}
	/* Narrower: the settings first, then what came in and went out under them; on a phone the window fills the screen. */
	@media (max-width: 62rem) {
		.scrim {
			padding: 0;
		}
		.window {
			border-radius: 0;
		}
		.cols {
			display: flex;
			flex-direction: column;
			overflow-y: auto;
		}
		.cols > section {
			flex: none;
			overflow: visible;
			border: 0;
			border-top: 1px solid var(--rule);
		}
		.settings {
			order: 1;
			border-top: 0 !important;
		}
		.in {
			order: 2;
		}
		.out {
			order: 3;
		}
	}
</style>
