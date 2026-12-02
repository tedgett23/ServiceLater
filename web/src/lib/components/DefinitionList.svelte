<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { listDefinitions, type DefinitionSummary } from '$lib/definitions';

	/**
	 * The list page every definition editor shares: each app's definitions of a kind, with which were changed or added
	 * here, and making a new one in an app. `names`, when given, are the only names a new one may take (a lifecycle
	 * is for a record type that has none yet); otherwise the name is typed.
	 */
	let {
		kind,
		title,
		intro,
		href,
		canCreate,
		noun,
		names = null,
		nameHint = 'Lowercase letters, digits and dashes.',
		labelOf = null
	}: {
		kind: string;
		title: string;
		intro: Snippet;
		/** Where one opens; a new one opens there too, before it is saved. */
		href: (app: string, name: string) => string;
		canCreate: boolean;
		noun: string;
		names?: ((taken: Set<string>) => { value: string; label: string }[]) | null;
		nameHint?: string;
		/** How one is named on the page, when the server's label is not it (a lifecycle shows its type's label). */
		labelOf?: ((d: DefinitionSummary) => string) | null;
	} = $props();
	const shown = (d: DefinitionSummary) => labelOf?.(d) ?? d.label;

	let items = $state<DefinitionSummary[]>([]);
	let apps = $state<string[]>([]);
	let loading = $state(true);
	let error = $state('');
	let app = $state('');
	let name = $state('');

	onMount(async () => {
		try {
			const res = await listDefinitions(kind);
			items = res.items;
			apps = res.apps;
			// ?app= comes from an app's page ("add one to this app").
			const asked = page.url.searchParams.get('app') ?? '';
			app = apps.includes(asked) ? asked : apps.includes('core-itsm') ? 'core-itsm' : (apps[0] ?? '');
		} catch (e) {
			error = e instanceof Error ? e.message : `Could not load the ${noun}s`;
		} finally {
			loading = false;
		}
	});

	const byApp = $derived(
		[...new Set(items.map((i) => i.app))].sort().map((a) => ({ app: a, items: items.filter((i) => i.app === a).sort((x, y) => shown(x).localeCompare(shown(y))) }))
	);
	const choices = $derived(names ? names(new Set(items.map((i) => i.name))) : null);

	function create(e: SubmitEvent) {
		e.preventDefault();
		const n = name.trim();
		if (app && n) void goto(href(app, n));
	}
</script>

<div class="page">
	<h1>{title}</h1>
	<div class="lede">{@render intro()}</div>

	{#if canCreate}
		<form class="new" aria-label="New {noun}" onsubmit={create}>
			<label class="field">
				<span>App</span>
				<select class="input" bind:value={app} required>
					{#each apps as a (a)}<option value={a}>{a}</option>{/each}
				</select>
			</label>
			<label class="field">
				<span>Name</span>
				{#if choices}
					<select class="input" bind:value={name} required>
						<option value="" disabled>Choose…</option>
						{#each choices as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
					</select>
				{:else}
					<input class="input" bind:value={name} required pattern="[a-z][a-z0-9_-]*" aria-describedby="new-name-hint" />
				{/if}
			</label>
			<button class="btn primary" disabled={!app || !name.trim()}>New {noun}</button>
			{#if !choices}<small class="hint" id="new-name-hint">{nameHint}</small>{/if}
		</form>
	{/if}

	{#if error}
		<p class="msg" role="alert">{error}</p>
	{:else if !loading && !items.length}
		<p class="msg">No app has one yet.</p>
	{/if}

	{#each byApp as g (g.app)}
		<section aria-labelledby="app-{g.app}">
			<h2 id="app-{g.app}">{g.app}</h2>
			<ul>
				{#each g.items as d (d.name)}
					<li>
						<a href={href(d.app, d.name)}>
							<span class="label">{shown(d)}</span>
							{#if shown(d) !== d.name}<code>{d.name}</code>{/if}
							{#if d.edited}<span class="badge">{d.shipped ? 'Edited here' : 'Added here'}</span>{/if}
						</a>
					</li>
				{/each}
			</ul>
		</section>
	{/each}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		box-sizing: border-box;
		padding: 1rem 1.25rem 2rem;
		max-width: 56rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	.lede {
		color: var(--ink-2);
		margin: 0.25rem 0 1rem;
	}
	.new {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: 0.6rem 0.75rem;
		padding: 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		margin-bottom: 1.25rem;
	}
	.field {
		display: grid;
		gap: 0.25rem;
	}
	.field span {
		font-size: 0.8125rem;
		font-weight: 600;
	}
	.hint {
		flex-basis: 100%;
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	h2 {
		margin: 1rem 0 0.4rem;
		font: 600 0.8125rem/1.3 var(--font-mono);
		color: var(--ink-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		border-top: 1px solid var(--rule);
	}
	li a {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.6rem 0.25rem;
		border-bottom: 1px solid var(--rule);
		color: var(--ink);
		text-decoration: none;
	}
	li a:hover {
		background: var(--hover);
	}
	.label {
		font-weight: 600;
	}
	code {
		color: var(--ink-2);
		font-size: 0.8rem;
	}
	.badge {
		margin-left: auto;
		padding: 0.05rem 0.4rem;
		border-radius: var(--radius);
		background: var(--marker);
		color: var(--on-marker);
		font-size: 0.72rem;
		font-weight: 700;
	}
	.msg {
		color: var(--ink-2);
	}
</style>
