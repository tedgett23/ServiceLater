<script lang="ts">
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { Background, Controls, SvelteFlow, type Connection, type Edge, type Node, type Viewport } from '@xyflow/svelte';
	import '@xyflow/svelte/dist/style.css';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import StepNode from './StepNode.svelte';
	import TriggerNode from './TriggerNode.svelte';
	import StepPalette from './StepPalette.svelte';
	import StepWindow from './StepWindow.svelte';
	import WorkflowSettings from './WorkflowSettings.svelte';
	import { autoLayout, NODE_H, NODE_W } from './layout';
	import { flowEdges, flowNodes, starterLines, TRIGGER } from './graph';
	import { exitsOf, freshId, linkOf, retarget, scriptTemplate, setLink, tidy, type Step, type StepType, type Schedule, type Webhook, type WorkflowActivity, type WorkflowDef, type WorkflowSave } from './workflow';

	/**
	 * The workflow builder: the steps as tiles to drag and connect, each opened in a window over the canvas (what came
	 * in, its settings, what went out); new steps from the palette; the workflow's own settings in a sheet beside it.
	 * It edits a copy; save sends the whole definition, which the server checks and installs (or answers with every
	 * problem). Positions are saved with it, so the canvas stays as it was arranged.
	 */
	let {
		def,
		editable,
		canScript = false,
		activity = null,
		onsave,
		tools
	}: {
		def: WorkflowDef;
		editable: boolean;
		/** May change scripts (scripts:edit), not only the rest of the workflow. */
		canScript?: boolean;
		/** Where the workflow's runs are, live; null hides it. */
		activity?: WorkflowActivity | null;
		onsave: (body: WorkflowSave) => Promise<boolean>;
		/** More controls for the toolbar, before Save (the page's "Show where its runs are"). */
		tools?: Snippet;
	} = $props();

	let steps = $state<Step[]>(untrack(() => structuredClone($state.snapshot(def.steps) as Step[])));
	let start = $state(untrack(() => def.start));
	let schedule = $state<Schedule | null>(untrack(() => (def.schedule ? structuredClone($state.snapshot(def.schedule) as Schedule) : null)));
	let webhook = $state<Webhook | null>(untrack(() => (def.webhook ? structuredClone($state.snapshot(def.webhook) as Webhook) : null)));
	let selectedId = $state<string | null>(null);
	/** The step open in the window, if any. */
	let openId = $state<string | null>(null);
	let panel = $state<'palette' | 'settings' | null>(null);
	let dirty = $state(false);
	let saving = $state(false);
	let nodes = $state.raw<Node[]>([]);
	let edges = $state.raw<Edge[]>([]);

	const nodeTypes = { step: StepNode, trigger: TriggerNode };
	const selected = $derived(steps.find((s) => s.id === selectedId) ?? null);
	const opened = $derived(steps.find((s) => s.id === openId) ?? null);

	/** Where each step is now: as dragged, else as saved, else laid out from the graph. */
	function positions(renamed?: { from: string; to: string }) {
		const auto = autoLayout(steps, start);
		const current = new Map(nodes.filter((n) => n.type === 'step').map((n) => [n.id === renamed?.from ? renamed.to : n.id, n.position]));
		return (id: string) => current.get(id) ?? def.layout[id] ?? auto.get(id) ?? { x: 0, y: 0 };
	}

	function rebuild(renamed?: { from: string; to: string }) {
		nodes = flowNodes(steps, start, positions(renamed), {
			editable,
			selectedId,
			activity: activity?.steps,
			starters: starterLines({ schedule, webhook, started_by: def.started_by })
		});
		edges = flowEdges(steps, start, { editable, trigger: true });
	}
	rebuild();
	// Runs move on their own: show them where they are now, keeping the tiles where they are.
	$effect(() => {
		void activity;
		untrack(() => rebuild());
	});
	// Where each step started out, so saving keeps only the positions someone set (moved here, or saved before), and an
	// edit of a shipped workflow does not carry a position for every step.
	const startedAt = new Map(untrack(() => nodes.filter((n) => n.type === 'step').map((n) => [n.id, { ...n.position }])));

	function changed(renamed?: { from: string; to: string }) {
		dirty = true;
		rebuild(renamed);
	}

	// ---- editing the graph ----

	function connect(c: Connection) {
		const s = steps.find((x) => x.id === c.source);
		if (!s || !c.sourceHandle || c.source === c.target || c.target === TRIGGER) return;
		setLink(s, c.sourceHandle, c.target);
		changed();
	}

	function removed({ nodes: gone, edges: cut }: { nodes: Node[]; edges: Edge[] }) {
		const goneIds = new Set(gone.filter((n) => n.type === 'step').map((n) => n.id));
		for (const e of cut) {
			if (e.source === TRIGGER || e.sourceHandle === 'repeat') continue;
			// The edge id is step:key, and a branch's key has a colon of its own.
			const at = e.id.indexOf(':');
			const s = steps.find((x) => x.id === e.id.slice(0, at));
			if (s) setLink(s, e.id.slice(at + 1), undefined);
		}
		if (goneIds.size) removeSteps(goneIds);
		changed();
	}

	function removeSteps(ids: Set<string>) {
		steps = steps.filter((s) => !ids.has(s.id));
		for (const s of steps) for (const id of ids) retarget(s, id, null);
		if (ids.has(start)) start = steps[0]?.id ?? '';
		if (selectedId && ids.has(selectedId)) selectedId = null;
		if (openId && ids.has(openId)) openId = null;
	}

	function add(type: StepType) {
		const id = freshId(steps, type);
		const near = selected ? nodes.find((n) => n.id === selected.id)?.position : undefined;
		const step: Step = { id, type };
		if (type === 'comment.add') step.body = { literal: '' };
		if (type === 'script') step.script = scriptTemplate;
		if (type === 'http.request') step.method = 'GET';
		if (type === 'query') step.find = { type: def.record_type };
		if (type === 'record.create') step.title = { literal: '' };
		if (type === 'notify') step.recipients = ['assignee'];
		steps = [...steps, step];
		// A new step after the selected one, joined to it when its way out is free.
		if (selected) {
			const exit = exitsOf(selected).find((e) => !linkOf(selected, e.key));
			if (exit) setLink(selected, exit.key, id);
		}
		if (!start) start = id;
		selectedId = id;
		rebuild();
		if (near) nodes = nodes.map((n) => (n.id === id ? { ...n, position: { x: near.x + 190, y: near.y } } : n));
		dirty = true;
		panel = null;
		openId = id;
	}

	function update(next: Step) {
		const prev = steps.find((s) => s.id === openId);
		if (!prev) return;
		const renamed = next.id !== prev.id ? { from: prev.id, to: next.id } : undefined;
		steps = steps.map((s) => (s.id === prev.id ? next : s));
		if (renamed) {
			for (const s of steps) retarget(s, renamed.from, renamed.to);
			if (start === renamed.from) start = renamed.to;
			selectedId = openId = renamed.to;
		}
		changed(renamed);
	}

	function openStep(id: string) {
		selectedId = openId = id;
		rebuild();
	}

	// ---- saving ----

	let problems = $state<string[]>([]);
	async function save() {
		saving = true;
		problems = [];
		const layout: Record<string, { x: number; y: number }> = {};
		for (const n of nodes) {
			if (n.type !== 'step') continue;
			const was = startedAt.get(n.id);
			const moved = !was || Math.round(was.x) !== Math.round(n.position.x) || Math.round(was.y) !== Math.round(n.position.y);
			if (moved || def.layout[n.id]) layout[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
		}
		try {
			if (await onsave({ record_type: def.record_type, start, steps: steps.map(tidy), layout, schedule: schedule ?? null, webhook: webhook ?? null })) dirty = false;
		} finally {
			saving = false;
		}
	}
	export function showProblems(list: string[]) {
		problems = list;
	}

	/** Lay every step out again from the graph, forgetting where they were dragged. */
	function tidyUp() {
		const auto = autoLayout(steps, start);
		nodes = nodes.map((n) => (n.type === 'step' ? { ...n, position: auto.get(n.id) ?? n.position } : n));
		rebuild();
		dirty = true;
	}

	// The canvas is fitted once it has a size; the run viewer explains why it does not trust fitView.
	// Below TOO_SMALL the whole workflow cannot be read, so it opens at READABLE instead.
	const TOO_SMALL = 0.45;
	const READABLE = 0.75;
	let cw = $state(0);
	let ch = $state(0);
	const initialViewport = $derived.by((): Viewport | undefined => {
		if (!cw || !ch) return undefined;
		return fitted(untrack(() => nodes), cw, ch, untrack(() => start));
	});
	function fitted(ns: Node[], w0: number, h0: number, first: string): Viewport {
		if (!ns.length) return { x: 40, y: 40, zoom: 1 };
		const xs = ns.map((n) => n.position.x);
		const ys = ns.map((n) => n.position.y);
		// Room for the names under the tiles and the labels beside their dots.
		const w = Math.max(...xs) + NODE_W + 90 - Math.min(...xs);
		const h = Math.max(...ys) + NODE_H + 50 - Math.min(...ys);
		const zoom = Math.min((w0 - 64) / Math.max(w, 1), (h0 - 64) / Math.max(h, 1), 1.15);
		if (zoom < TOO_SMALL) {
			const s = ns.find((n) => n.id === first) ?? ns[0];
			return { zoom: READABLE, x: 200 - s.position.x * READABLE, y: h0 / 2 - (s.position.y + NODE_H / 2) * READABLE };
		}
		return { zoom, x: (w0 - w * zoom) / 2 - (Math.min(...xs) - 20) * zoom, y: (h0 - h * zoom) / 2 - Math.min(...ys) * zoom };
	}
	$effect(() => {
		void lifecycle.ensure();
	});
</script>

<div class="builder">
	<div class="toolbar" role="toolbar" aria-label="Workflow">
		{#if editable}
			<button type="button" class="btn" aria-pressed={panel === 'palette'} onclick={() => (panel = panel === 'palette' ? null : 'palette')}>
				<svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path d="M12 5v14M5 12h14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" /></svg>
				Add a step
			</button>
		{/if}
		<button type="button" class="btn" aria-pressed={panel === 'settings'} onclick={() => (panel = panel === 'settings' ? null : 'settings')}>Settings</button>
		<span class="hint">{editable ? 'Click a step to open it. Drag from a dot to connect; select a connection and press Delete to remove it.' : 'Click a step to see it.'}</span>
		<div class="end">
			{@render tools?.()}
			{#if editable}<button class="btn primary" disabled={!dirty || saving} onclick={save}>{saving ? 'Saving…' : 'Save'}</button>{/if}
		</div>
	</div>

	{#if problems.length}
		<div class="problems" role="alert">
			<p>It was not saved:</p>
			<ul>
				{#each problems as p, i (i)}<li>{p}</li>{/each}
			</ul>
		</div>
	{/if}

	<div class="canvas" bind:clientWidth={cw} bind:clientHeight={ch} aria-label="Workflow diagram" role="figure">
		{#if initialViewport}
			<SvelteFlow
				bind:nodes
				bind:edges
				{nodeTypes}
				{initialViewport}
				minZoom={0.1}
				colorMode="system"
				nodesDraggable={editable}
				nodesConnectable={editable}
				elementsSelectable
				deleteKey={editable && !openId ? ['Backspace', 'Delete'] : null}
				onconnect={connect}
				ondelete={removed}
				onnodeclick={({ node }) => (node.type === 'trigger' ? (panel = 'settings') : openStep(node.id))}
				onpaneclick={() => (selectedId = null)}
				onnodedragstop={() => (dirty = true)}
				proOptions={{ hideAttribution: true }}
			>
				<Background gap={20} />
				<Controls showLock={false} />
			</SvelteFlow>
		{/if}
		{#if editable}<button type="button" class="btn tidy" onclick={tidyUp}>Tidy up</button>{/if}
		{#if panel === 'palette'}
			<StepPalette after={selected?.id ?? null} onpick={add} onclose={() => (panel = null)} />
		{:else if panel === 'settings'}
			<WorkflowSettings {def} {steps} {editable} {activity} bind:start bind:schedule bind:webhook onchange={() => changed()} onclose={() => (panel = null)} />
		{/if}
	</div>
</div>

{#if opened}
	{#key opened.id}
		<StepWindow
			{def}
			step={opened}
			{steps}
			isStart={opened.id === start}
			{editable}
			{canScript}
			here={activity?.in_flight.filter((r) => r.step === opened.id) ?? []}
			{dirty}
			{saving}
			{problems}
			onsave={save}
			onchange={update}
			onstart={() => ((start = opened.id), changed())}
			ondelete={() => (removeSteps(new Set([opened.id])), changed())}
			onopen={openStep}
			onclose={() => (openId = null)}
		/>
	{/key}
{/if}

<style>
	/* The builder fills what the page leaves it: the toolbar, then the canvas to the bottom of the window. */
	.builder {
		flex: 1 1 auto;
		min-height: 30rem;
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 0.6rem;
	}
	.toolbar .btn[aria-pressed='true'] {
		background: var(--blue-soft);
		color: var(--blue);
		border-color: color-mix(in srgb, var(--blue) 40%, var(--rule));
	}
	.toolbar .hint {
		flex: 1 1 16rem;
		min-width: 0;
	}
	.end {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		margin-left: auto;
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.82rem;
	}
	.problems {
		padding: 0.6rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
	}
	.problems p {
		font-weight: 700;
		color: var(--red);
	}
	.problems ul {
		margin: 0.3rem 0 0;
		padding-left: 1.2rem;
		font-size: 0.9rem;
	}
	.canvas {
		position: relative;
		flex: 1 1 auto;
		min-height: 22rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		overflow: hidden;
		/* Connections that read in both themes. */
		--xy-edge-stroke-default: color-mix(in srgb, var(--ink-2) 75%, transparent);
		--xy-edge-stroke-width-default: 1.6;
		--xy-background-color-default: var(--surface);
		--xy-background-pattern-dots-color-default: color-mix(in srgb, var(--ink-2) 35%, transparent);
		--xy-edge-label-background-color-default: var(--surface);
		--xy-edge-label-color-default: var(--ink-2);
	}
	.tidy {
		position: absolute;
		left: 3.25rem;
		bottom: 0.9rem;
		z-index: 4;
		height: 2rem;
		font-size: 0.8rem;
	}
	@media (max-width: 62rem) {
		.canvas {
			flex: none;
			height: min(34rem, calc(100dvh - 12rem));
		}
	}
</style>
