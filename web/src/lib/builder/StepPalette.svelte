<script lang="ts">
	import StepIcon from './StepIcon.svelte';
	import { paletteGroups, stepKind } from './kinds';
	import { typeInfo, type StepType } from './workflow';

	/** The steps to add, by group, with a search. A pick goes after the selected step (onpick), or on its own. */
	let { after = null, onpick, onclose }: { after?: string | null; onpick: (t: StepType) => void; onclose: () => void } = $props();

	let q = $state('');
	let search = $state<HTMLInputElement>();
	$effect(() => search?.focus());
	const groups = $derived(
		paletteGroups
			.map((g) => ({
				...g,
				types: g.types.filter((t) => {
					const i = typeInfo(t);
					const s = q.trim().toLowerCase();
					return !s || t.includes(s) || i?.label.toLowerCase().includes(s) || i?.help.toLowerCase().includes(s);
				})
			}))
			.filter((g) => g.types.length)
	);
	const first = $derived(groups[0]?.types[0]);
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<aside class="palette" aria-label="Add a step" onkeydown={(e) => e.key === 'Escape' && onclose()}>
	<div class="head">
		<h2>Add a step</h2>
		<button type="button" class="btn icon" aria-label="Close" onclick={onclose}>✕</button>
	</div>
	<label class="sr-only" for="palette-search">Search steps</label>
	<input
		id="palette-search"
		bind:this={search}
		bind:value={q}
		placeholder="Search steps…"
		autocomplete="off"
		onkeydown={(e) => {
			if (e.key === 'Enter' && first) onpick(first);
		}}
	/>
	<p class="hint">{after ? `It goes after ${after}, on its first free way out.` : 'Select a step first to join the new one to it.'}</p>
	<div class="list">
		{#each groups as g (g.label)}
			<h3>{g.label}</h3>
			<ul>
				{#each g.types as t (t)}
					{@const info = typeInfo(t)}
					<li>
						<button type="button" class="item" onclick={() => onpick(t)}>
							<span class="tl" style="--k: var(--kind-{stepKind(t)}); --k-soft: var(--kind-{stepKind(t)}-soft)"><StepIcon type={t} size={16} /></span>
							<span class="txt"><b>{info?.label}</b><span>{info?.help}</span></span>
						</button>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="hint">No step matches “{q}”.</p>
		{/each}
	</div>
</aside>

<style>
	.palette {
		position: absolute;
		top: 0.75rem;
		right: 0.75rem;
		bottom: 0.75rem;
		z-index: 5;
		width: min(21rem, calc(100% - 1.5rem));
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		box-sizing: border-box;
		padding: 0.85rem;
		border: 1px solid var(--rule);
		border-radius: 12px;
		background: var(--raised);
		box-shadow: var(--shadow-pop);
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	h2 {
		font: 650 0.95rem/1.3 var(--font-display);
	}
	.icon {
		width: 2rem;
		height: 2rem;
		padding: 0;
		justify-content: center;
	}
	input {
		height: 2.25rem;
		padding: 0 0.6rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--ground);
		color: var(--ink);
	}
	.hint {
		font-size: 0.75rem;
		color: var(--ink-2);
	}
	.list {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
	}
	h3 {
		margin: 0.7rem 0 0.25rem;
		font-size: 0.72rem;
		font-weight: 650;
		color: var(--ink-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.item {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		width: 100%;
		padding: 0.4rem 0.45rem;
		border: 0;
		border-radius: var(--radius);
		background: none;
		color: var(--ink);
		text-align: left;
		cursor: pointer;
	}
	.item:hover,
	.item:focus-visible {
		background: var(--hover);
	}
	.tl {
		flex: none;
		width: 1.9rem;
		height: 1.9rem;
		border-radius: 8px;
		display: grid;
		place-items: center;
		background: var(--k-soft);
		color: var(--k);
	}
	.txt {
		display: grid;
		min-width: 0;
	}
	.txt b {
		font-size: 0.82rem;
		font-weight: 600;
	}
	.txt span {
		font-size: 0.72rem;
		color: var(--ink-2);
		line-height: 1.3;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
</style>
