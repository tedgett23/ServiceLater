<script lang="ts">
	import { api } from '$lib/api';

	/**
	 * A reference field's control: chooses a person, a group or a row of an app's table (`to`, as the field says) by
	 * searching the server's `GET /references`. Shows the chosen one's name (from `name`, the response's ref_labels),
	 * with Change and Clear. Reports the id, or null when cleared. `id` goes on whatever takes focus first, so the
	 * field's label points at it.
	 */
	let {
		id,
		to,
		label,
		value,
		name,
		required = false,
		disabled = false,
		describedBy,
		onchange
	}: {
		id: string;
		to: string;
		label: string;
		value: string | null;
		name: string | undefined;
		required?: boolean;
		disabled?: boolean;
		describedBy?: string;
		onchange: (id: string | null) => void;
	} = $props();

	type Option = { id: string; label: string; detail?: string };
	let search = $state('');
	let found = $state<Option[]>([]);
	let looked = $state(false);
	let choosing = $state(false);
	// The name of one chosen here, until the response that saved it names it.
	let picked = $state<{ id: string; label: string } | null>(null);
	let timer: ReturnType<typeof setTimeout>;
	let seq = 0;

	const shownName = $derived(value ? (picked?.id === value ? picked.label : (name ?? 'Removed')) : '');
	const placeholder = $derived(to === 'person' ? 'Search by name or email' : 'Search by name');

	function look() {
		clearTimeout(timer);
		const mine = ++seq;
		timer = setTimeout(async () => {
			try {
				const got = await api<Option[]>(`/api/v1/references?${new URLSearchParams({ to, q: search.trim() })}`);
				if (mine === seq) found = got;
			} catch {
				if (mine === seq) found = [];
			}
			if (mine === seq) looked = true;
		}, 150);
	}

	function start() {
		choosing = true;
		search = '';
		look();
	}

	function choose(o: Option | null) {
		picked = o ? { id: o.id, label: o.label } : null;
		choosing = false;
		search = '';
		found = [];
		looked = false;
		onchange(o?.id ?? null);
	}
</script>

<div class="ref">
	{#if value && !choosing}
		<div class="chosen">
			<button
				{id}
				type="button"
				class="name"
				{disabled}
				aria-label="{label}: {shownName}"
				aria-describedby={describedBy}
				onclick={start}
				title="Change {label.toLowerCase()}"
			>
				{shownName}
			</button>
			{#if !disabled && !required}
				<button type="button" class="btn quiet" onclick={() => choose(null)} aria-label="Clear {label.toLowerCase()}">Clear</button>
			{/if}
		</div>
	{:else}
		<!-- svelte-ignore a11y_autofocus -->
		<input
			{id}
			type="search"
			bind:value={search}
			oninput={look}
			onfocus={() => !looked && look()}
			onkeydown={(e) => {
				if (e.key === 'Enter') {
					e.preventDefault();
					if (found.length) choose(found[0]);
				}
				if (e.key === 'Escape' && value) choosing = false;
			}}
			{placeholder}
			autocomplete="off"
			autofocus={choosing}
			aria-describedby={describedBy}
			{disabled}
			required={required && !value}
		/>
		{#if looked && found.length === 0}<p class="none">Nothing matches.</p>{/if}
		{#if found.length}
			<ul class="found" aria-label="{label}: choices">
				{#each found as o (o.id)}
					<li>
						<button type="button" onclick={() => choose(o)}><strong>{o.label}</strong>{#if o.detail}<span>{o.detail}</span>{/if}</button>
					</li>
				{/each}
			</ul>
		{/if}
	{/if}
</div>

<style>
	.ref {
		display: grid;
		gap: 0.35rem;
	}
	.chosen {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-height: 2.5rem;
	}
	.name {
		flex: 1;
		min-height: 2.5rem;
		padding: 0.45rem 0.7rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
		font: inherit;
		font-weight: 550;
		text-align: left;
		cursor: pointer;
	}
	.name:disabled {
		cursor: not-allowed;
		opacity: 0.7;
	}
	.quiet {
		min-height: 2rem;
		font-weight: 500;
	}
	.found {
		list-style: none;
		margin: 0;
		padding: 0;
		max-height: 16rem;
		overflow: auto;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
	}
	.found li + li {
		border-top: 1px solid var(--rule);
	}
	.found button {
		display: flex;
		gap: 0.5rem;
		align-items: baseline;
		width: 100%;
		padding: 0.45rem 0.6rem;
		border: 0;
		background: none;
		color: var(--ink);
		font: inherit;
		text-align: left;
		cursor: pointer;
		overflow-wrap: anywhere;
	}
	.found button:hover,
	.found button:focus-visible {
		background: var(--hover);
	}
	.found span {
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	.none {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.85rem;
	}
</style>
