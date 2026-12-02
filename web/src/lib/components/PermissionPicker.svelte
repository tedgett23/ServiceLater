<script lang="ts">
	import type { PermissionInfo } from '$lib/types';

	/**
	 * Choosing permissions from the catalog (GET /permissions), records first, with a filter. Shared by the role editor
	 * and an app's manifest, so permissions are picked the same way everywhere.
	 */
	let {
		chosen = $bindable(),
		catalog,
		legend = 'What it allows',
		readonly = false
	}: { chosen: string[]; catalog: PermissionInfo[]; legend?: string; readonly?: boolean } = $props();

	const uid = $props.id();
	let filter = $state('');
	const groups = $derived.by(() => {
		const f = filter.trim().toLowerCase();
		// A permission held but not in the catalog (an app's notify:/http: capability) still shows, so it can be taken away.
		const all = [...catalog, ...chosen.filter((c) => !catalog.some((p) => p.name === c)).map((name) => ({ name, description: '' }))];
		const shown = all.filter((p) => !f || p.name.includes(f) || p.description.toLowerCase().includes(f));
		return [
			{ label: 'Records', items: shown.filter((p) => p.name.startsWith('records:')) },
			{ label: 'Everything else', items: shown.filter((p) => !p.name.startsWith('records:')) }
		].filter((g) => g.items.length);
	});
	function toggle(p: string, on: boolean) {
		chosen = on ? [...chosen.filter((c) => c !== p), p] : chosen.filter((c) => c !== p);
	}
</script>

<fieldset>
	<legend>{legend} <span class="count">{chosen.length} chosen</span></legend>
	<label class="sr-only" for="{uid}-filter">Find a permission</label>
	<input id="{uid}-filter" class="input" type="search" bind:value={filter} placeholder="Find a permission…" />
	<div class="perms">
		{#each groups as g (g.label)}
			<h3>{g.label}</h3>
			{#each g.items as p (p.name)}
				<label class="perm">
					<input type="checkbox" checked={chosen.includes(p.name)} disabled={readonly} onchange={(e) => toggle(p.name, e.currentTarget.checked)} />
					<span><code>{p.name}</code> <span class="desc">{p.description}</span></span>
				</label>
			{/each}
		{/each}
	</div>
</fieldset>

<style>
	fieldset {
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		padding: 0.6rem 0.75rem 0.75rem;
		display: grid;
		gap: 0.5rem;
		min-width: 0;
		margin: 0;
	}
	legend {
		font-weight: 600;
		font-size: 0.875rem;
		padding: 0 0.25rem;
	}
	.count {
		color: var(--ink-2);
		font-size: 0.8rem;
		font-weight: 400;
	}
	.perms {
		max-height: 22rem;
		overflow-y: auto;
		display: grid;
		gap: 0.15rem;
	}
	h3 {
		margin: 0.5rem 0 0.15rem;
		font-size: 0.75rem;
		color: var(--ink-2);
	}
	.perm {
		display: flex;
		align-items: flex-start;
		gap: 0.5rem;
		font-size: 0.85rem;
		padding: 0.2rem 0;
	}
	.perm code {
		font-size: 0.78rem;
	}
	.desc {
		color: var(--ink-2);
	}
</style>
