<script lang="ts">
	import AppIcon from './AppIcon.svelte';
	import { ICONS } from '$lib/icons';

	/** Choosing a picture from the set apps may name (lib/icons.ts, apps.Icons): catalog items, app sections. */
	let {
		value = $bindable(),
		legend = 'Picture',
		readonly = false,
		none = ''
	}: { value: string | undefined; legend?: string; readonly?: boolean; /** Offer no picture, labelled so. */ none?: string } = $props();
	const uid = $props.id();
</script>

<fieldset class="icons" disabled={readonly}>
	<legend>{legend}</legend>
	{#if none}
		<label class="icon none" title={none}>
			<input type="radio" name="{uid}-icon" checked={!value} onchange={() => (value = undefined)} />
			<span>—</span>
			<span class="sr-only">{none}</span>
		</label>
	{/if}
	{#each ICONS as name (name)}
		<label class="icon" title={name}>
			<input type="radio" name="{uid}-icon" value={name} checked={value === name} onchange={() => (value = name)} />
			<span><AppIcon {name} /></span>
			<span class="sr-only">{name}</span>
		</label>
	{/each}
</fieldset>

<style>
	.icons {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.icons legend {
		width: 100%;
		margin-bottom: 0.3rem;
		font-size: 0.8125rem;
		font-weight: 550;
		color: var(--ink-2);
	}
	.icon input {
		position: absolute;
		opacity: 0;
	}
	.icon span:first-of-type {
		display: grid;
		place-items: center;
		width: 2.6rem;
		height: 2.6rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		color: var(--ink-2);
		cursor: pointer;
	}
	.icon input:checked + span {
		border-color: var(--blue);
		box-shadow: inset 0 0 0 1px var(--blue);
		background: var(--blue-soft);
		color: var(--blue);
	}
	.icon input:focus-visible + span {
		outline: 2px solid var(--blue);
		outline-offset: 2px;
	}
</style>
