<script lang="ts">
	import { untrack } from 'svelte';
	import { Background, Controls, SvelteFlow, type Edge, type Node, type Viewport } from '@xyflow/svelte';
	import '@xyflow/svelte/dist/style.css';
	import StepNode from './StepNode.svelte';
	import TriggerNode from './TriggerNode.svelte';
	import { autoLayout, NODE_H, NODE_W } from './layout';
	import { flowEdges, flowNodes, transitions, type RunState } from './graph';
	import type { Step } from './workflow';

	/**
	 * A run drawn on the builder's canvas: the workflow as it was when the run started, the path it took in green with
	 * how often each connection was taken, where it is now marked, a failure in red, and what it never reached faded.
	 * Read-only; clicking a step reports it (onselect).
	 */
	let {
		definition,
		taken,
		standing,
		selected = null,
		onselect
	}: {
		definition: { start: string; steps: Step[]; layout: Record<string, { x: number; y: number }> };
		/** The steps the run took, in order. */
		taken: { step_id: string }[];
		standing: (id: string) => { visits: number; state: RunState };
		selected?: string | null;
		onselect?: (id: string) => void;
	} = $props();

	const nodeTypes = { step: StepNode, trigger: TriggerNode };
	let nodes = $state.raw<Node[]>([]);
	let edges = $state.raw<Edge[]>([]);
	function build() {
		const auto = autoLayout(definition.steps, definition.start);
		const at = (id: string) => definition.layout[id] ?? auto.get(id) ?? { x: 0, y: 0 };
		nodes = flowNodes(definition.steps, definition.start, at, { editable: false, selectedId: selected, run: standing });
		edges = flowEdges(definition.steps, definition.start, { editable: false, taken: transitions(taken) });
	}
	// Built before the first fit (the viewport is worked out from them), then again as the run moves.
	untrack(build);
	$effect(build);

	let cw = $state(0);
	let ch = $state(0);
	const initialViewport = $derived.by((): Viewport | undefined => {
		if (!cw || !ch) return undefined;
		const ns = untrack(() => nodes);
		if (!ns.length) return { x: 40, y: 40, zoom: 1 };
		const xs = ns.map((n) => n.position.x);
		const ys = ns.map((n) => n.position.y);
		const w = Math.max(...xs) + NODE_W + 90 - Math.min(...xs);
		const h = Math.max(...ys) + NODE_H + 50 - Math.min(...ys);
		const zoom = Math.max(0.35, Math.min((cw - 48) / Math.max(w, 1), (ch - 48) / Math.max(h, 1), 1.1));
		return { zoom, x: Math.max(24, (cw - w * zoom) / 2) - (Math.min(...xs) - 20) * zoom, y: Math.max(16, (ch - h * zoom) / 2) - Math.min(...ys) * zoom };
	});
</script>

<div class="canvas" bind:clientWidth={cw} bind:clientHeight={ch} role="figure" aria-label="The path this run took">
	{#if initialViewport}
		<SvelteFlow
			bind:nodes
			bind:edges
			{nodeTypes}
			{initialViewport}
			minZoom={0.1}
			colorMode="system"
			nodesDraggable={false}
			nodesConnectable={false}
			elementsSelectable
			deleteKey={null}
			onnodeclick={({ node }) => node.type === 'step' && onselect?.(node.id)}
			proOptions={{ hideAttribution: true }}
		>
			<Background gap={20} />
			<Controls showLock={false} />
		</SvelteFlow>
	{/if}
</div>

<style>
	.canvas {
		position: relative;
		width: 100%;
		height: 100%;
		min-height: 16rem;
		background: var(--surface);
		--xy-background-color-default: var(--surface);
		--xy-background-pattern-dots-color-default: color-mix(in srgb, var(--ink-2) 35%, transparent);
		--xy-edge-label-background-color-default: var(--surface);
		--xy-edge-label-color-default: var(--green);
	}
</style>
