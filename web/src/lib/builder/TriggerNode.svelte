<script lang="ts">
	import { Handle, Position, type NodeProps } from '@xyflow/svelte';
	import StepIcon from './StepIcon.svelte';

	/** What starts the workflow, drawn before its first step: rules, schedules, webhooks, other workflows, by hand. */
	let { data }: NodeProps = $props();
	const d = $derived(data as { starters: string[] });
	const line = $derived(d.starters.length > 1 ? `${d.starters[0]} +${d.starters.length - 1}` : (d.starters[0] ?? 'By hand'));
</script>

<div class="trigger" title={d.starters.join('\n')}>
	<StepIcon type="trigger" size={28} />
	<Handle type="source" position={Position.Right} isConnectable={false} />
	<div class="caption">
		<span class="name">When started</span>
		<span class="what">{line}</span>
	</div>
</div>

<style>
	.trigger {
		position: relative;
		box-sizing: border-box;
		width: 100%;
		height: 100%;
		display: grid;
		place-items: center;
		border: 1.5px solid color-mix(in srgb, var(--marker) 70%, var(--rule));
		border-radius: 36px 16px 16px 36px;
		background: var(--marker-soft);
		color: var(--marker-ink);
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
	}
	.what {
		color: var(--ink-2);
		font-size: 11px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.trigger :global(.svelte-flow__handle) {
		width: 10px;
		height: 10px;
		background: var(--ink-2);
		border: 2px solid var(--surface);
	}
</style>
