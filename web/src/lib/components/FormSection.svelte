<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * One section of a definition editor's form (Statuses, Moves, Message, Fields…): a heading, a hint beside it, and its
	 * controls. Every definition form is built from these, so they all read the same.
	 */
	let { title, hint = '', children }: { title: string; hint?: string; children: Snippet } = $props();
	const uid = $props.id();
</script>

<section class="section" aria-labelledby="{uid}-h">
	<div class="head">
		<h2 id="{uid}-h">{title}</h2>
		{#if hint}<span class="hint">{hint}</span>{/if}
	</div>
	<div class="body">{@render children()}</div>
</section>

<style>
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.25rem 1rem;
		margin-bottom: 0.5rem;
	}
	h2 {
		font: 650 1rem/1.3 var(--font-display);
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.body {
		display: grid;
		gap: 0.75rem;
		min-width: 0;
	}
</style>
