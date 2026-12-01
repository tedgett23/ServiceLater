<script lang="ts">
	import { Handle, Position, type NodeProps } from '@xyflow/svelte';
	import StepIcon from './StepIcon.svelte';
	import type { StepKind } from './kinds';
	import type { Exit, StepActivity } from './workflow';

	/**
	 * One step on the canvas: a tile in its kind's colour with the type's icon, its name and what it does underneath, a
	 * dot to connect into on the left and one per way out on the right (labelled when there is more than next). In the
	 * builder it carries where runs are (activity); in a run, how this run went there (run).
	 */
	interface StepNodeData {
		id: string;
		type: string;
		kind: StepKind;
		summary: string;
		start: boolean;
		exits: Exit[];
		editable: boolean;
		activity?: StepActivity;
		run?: { visits: number; state: 'visited' | 'current' | 'failed' | 'pending' };
		[key: string]: unknown;
	}
	let { data, selected }: NodeProps = $props();
	const d = $derived(data as StepNodeData);
	const live = $derived(!!d.activity?.now);
	const labelled = $derived(d.exits.length > 1 || (d.exits.length === 1 && d.exits[0].key !== 'next'));
	const top = (i: number, n: number) => `${((i + 1) * 100) / (n + 1)}%`;
	const caption = $derived.by(() => {
		if (!d.run) return d.summary;
		if (d.run.state === 'pending') return 'Not reached';
		return d.run.visits === 1 ? 'Once' : `${d.run.visits} times`;
	});
</script>

<div
	class="step {d.kind} {d.run?.state ?? ''}"
	class:selected
	class:live
	class:ends={d.type === 'end'}
	style="--k: var(--kind-{d.kind}); --k-soft: var(--kind-{d.kind}-soft)"
>
	<Handle type="target" position={Position.Left} isConnectable={d.editable} />
	<StepIcon type={d.type} size={28} />
	{#if d.run?.state === 'visited' || d.run?.state === 'current'}
		<span class="badge ok" title="Reached">
			<svg viewBox="0 0 24 24" width="11" height="11" aria-hidden="true"><path d="M5 12l5 5 9-10" fill="none" stroke="currentColor" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round" /></svg>
		</span>
	{:else if d.run?.state === 'failed'}
		<span class="badge bad" title="Failed here">!</span>
	{:else if d.activity?.now}
		<span class="badge now">{d.activity.now} here now</span>
	{:else if d.activity?.visits}
		<span class="badge count" title="{d.activity.visits} visits in the last 7 days">{d.activity.visits}</span>
	{/if}
	{#if d.activity?.failed}<span class="badge failed" title="{d.activity.failed} failed in the last 7 days">{d.activity.failed} failed</span>{/if}
	{#each d.exits as e, i (e.key)}
		<Handle type="source" id={e.key} position={Position.Right} style="top: {top(i, d.exits.length)}" isConnectable={d.editable} class={e.key === 'on_error' || e.key === 'on_timeout' ? 'err' : ''} />
		{#if labelled}<span class="exit" class:err={e.key === 'on_error'} style="top: {top(i, d.exits.length)}">{e.label}</span>{/if}
	{/each}
	{#if d.type === 'repeat'}<Handle type="source" id="repeat" position={Position.Bottom} isConnectable={false} class="loop" />{/if}
	<div class="caption">
		<span class="name">{d.id}</span>
		<span class="what">{caption}</span>
	</div>
</div>

<style>
	.step {
		position: relative;
		box-sizing: border-box;
		width: 100%;
		height: 100%;
		display: grid;
		place-items: center;
		border: 1.5px solid color-mix(in srgb, var(--k) 35%, var(--rule));
		border-radius: 16px;
		background: var(--raised);
		color: var(--k);
		box-shadow: var(--shadow);
		transition: box-shadow 0.15s;
	}
	.step.ends {
		border-radius: 16px 36px 36px 16px;
	}
	.step:hover {
		box-shadow: var(--shadow-pop);
	}
	.step.selected {
		border-color: var(--blue);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--blue) 22%, transparent);
	}
	.step.live {
		border-color: var(--marker);
		box-shadow: 0 0 0 4px var(--marker-soft);
	}
	/* In a run: the path it took is green, where it is now is marked, a failure red, and what it never reached faded. */
	.step.visited {
		border: 2px solid var(--green);
	}
	.step.current {
		border: 2px solid var(--marker);
		box-shadow: 0 0 0 4px var(--marker-soft);
	}
	.step.failed {
		border: 2px solid var(--red);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--red) 15%, transparent);
	}
	.step.pending {
		border-style: dashed;
		opacity: 0.5;
	}
	.caption {
		position: absolute;
		top: calc(100% + 6px);
		left: 50%;
		transform: translateX(-50%);
		width: 170px;
		display: grid;
		text-align: center;
		line-height: 1.25;
		pointer-events: none;
	}
	.name {
		color: var(--ink);
		font-size: 12.5px;
		font-weight: 650;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.what {
		color: var(--ink-2);
		font-size: 11px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.badge {
		position: absolute;
		right: -10px;
		top: -10px;
		min-width: 20px;
		height: 20px;
		box-sizing: border-box;
		padding: 0 5px;
		border-radius: 10px;
		border: 2px solid var(--surface);
		display: grid;
		place-items: center;
		font-size: 10.5px;
		font-weight: 700;
		white-space: nowrap;
		color: var(--ink-2);
		background: var(--hover);
	}
	.badge.now {
		background: var(--marker);
		color: var(--on-marker);
	}
	.badge.ok {
		background: var(--green);
		color: var(--surface);
		padding: 0;
	}
	.badge.bad {
		background: var(--red);
		color: var(--surface);
	}
	.badge.failed {
		top: auto;
		bottom: -10px;
		background: var(--red);
		color: var(--surface);
	}
	/* Outside the tile, just right of its dot, over the connection: which way out it is. */
	.exit {
		position: absolute;
		left: calc(100% + 9px);
		transform: translateY(-50%);
		padding: 0 3px;
		border-radius: 3px;
		background: var(--surface);
		font-size: 10.5px;
		line-height: 14px;
		color: var(--ink-2);
		white-space: nowrap;
		pointer-events: none;
	}
	.exit.err {
		color: var(--red);
	}
	.step :global(.svelte-flow__handle) {
		width: 10px;
		height: 10px;
		background: var(--ink-2);
		border: 2px solid var(--surface);
	}
	.step :global(.svelte-flow__handle.target) {
		background: var(--surface);
		border-color: var(--ink-2);
	}
	.step :global(.svelte-flow__handle.err) {
		background: var(--red);
	}
	/* The repeat's way back to the start sits under its caption, out of the way. */
	.step :global(.svelte-flow__handle.loop) {
		bottom: -44px;
		width: 6px;
		height: 6px;
		opacity: 0;
	}
</style>
