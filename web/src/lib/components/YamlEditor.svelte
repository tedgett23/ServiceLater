<script lang="ts">
	import { onMount } from 'svelte';
	import type { YamlView } from '$lib/yamlEditor';

	/** A YAML file in CodeMirror, loaded only when one is shown. */
	let { value, readonly = false, label = 'YAML', onchange }: { value: string; readonly?: boolean; label?: string; onchange: (text: string) => void } = $props();

	let host: HTMLDivElement;
	let view: YamlView | null = null;
	let failed = $state(false);

	onMount(() => {
		let gone = false;
		import('$lib/yamlEditor')
			.then((m) => {
				if (!gone) view = m.createYamlEditor(host, value, readonly, label, onchange);
			})
			.catch(() => (failed = true));
		return () => {
			gone = true;
			view?.destroy();
		};
	});

	$effect(() => {
		view?.setText(value);
	});
</script>

{#if failed}
	<textarea class="fallback" aria-label={label} {readonly} {value} oninput={(e) => onchange(e.currentTarget.value)}></textarea>
{/if}
<div class="yaml" bind:this={host}></div>

<style>
	.yaml {
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		overflow: hidden;
		background: var(--raised);
	}
	.fallback {
		width: 100%;
		min-height: 18rem;
		font: 0.8125rem/1.5 var(--font-mono);
	}
</style>
