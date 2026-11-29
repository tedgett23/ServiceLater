<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { summary, type RuleSummary } from '$lib/rules';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const editor = $derived(can(data.user, P.rulesEdit));
	let items = $state<RuleSummary[]>([]);
	let apps = $state<string[]>([]);
	let error = $state('');
	let loading = $state(true);
	let newApp = $state('');
	let newName = $state('');
	let newType = $state('incident');

	onMount(async () => {
		void lifecycle.ensure();
		try {
			const [r, w] = await Promise.all([api<{ items: RuleSummary[] }>('/api/v1/rules'), api<{ apps: { name: string }[] }>('/api/v1/workflows').catch(() => ({ apps: [] }))]);
			items = r.items;
			apps = [...new Set([...w.apps.map((a) => a.name), ...r.items.map((x) => x.app)])].sort();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the rules';
		} finally {
			loading = false;
		}
		newApp = apps.includes('core-itsm') ? 'core-itsm' : (apps[0] ?? '');
	});

	// The app that looks after the chosen type (whose lifecycle it uses) is the natural owner of a rule for it.
	$effect(() => {
		const owner = lifecycle.byType[newType]?.app;
		if (owner && apps.includes(owner)) newApp = owner;
	});

	const appLabel = (name: string) => (name.charAt(0).toUpperCase() + name.slice(1)).replaceAll('-', ' ').replace(/\bitsm\b/i, 'ITSM').replace(/\bcmdb\b/i, 'CMDB');
	const typeLabel = (t: string) => (t === 'task' ? 'Every record type' : lifecycle.typeLabel(t));
	const byApp = $derived(
		Object.entries(items.reduce<Record<string, RuleSummary[]>>((acc, i) => ((acc[i.app] ??= []).push(i), acc), {})).sort(([a], [b]) => a.localeCompare(b))
	);

	function create(e: Event) {
		e.preventDefault();
		const name = newName.trim();
		if (!name || !newApp) return;
		void goto(`/rules/${newApp}/${name}?new=${encodeURIComponent(newType)}`);
	}
</script>

<svelte:head><title>Rules – ServiceLater</title></svelte:head>

<div class="page">
	<h1>Rules</h1>
	<p class="lede">
		What happens as records are saved: fields set, saves refused, people told, workflows started. Each rule belongs to an app; changes made here
		are kept on top of the app's own and can be undone.
	</p>

	{#if error}<p class="error" role="alert">{error}</p>{:else if !loading && items.length === 0}<p class="msg">No rules are installed.</p>{/if}

	{#each byApp as [app, list] (app)}
		<section aria-labelledby="app-{app}">
			<h2 id="app-{app}">{appLabel(app)} <span class="app">{app}</span></h2>
			<ul class="rows">
				{#each list as r (r.name)}
					<li>
						<a href="/rules/{r.app}/{r.name}">
							<span class="name">{r.name}</span>
							{#if r.edited}<span class="badge">Edited here</span>{/if}
							<span class="meta">{typeLabel(r.record_type)} · {summary(r)}</span>
						</a>
					</li>
				{/each}
			</ul>
		</section>
	{/each}

	{#if editor && apps.length}
		<form class="new" onsubmit={create} aria-labelledby="new-h">
			<h2 id="new-h">New rule</h2>
			<p class="hint">It belongs to an app: it can name the app's message templates and workflows, and an afterwards rule acts as the app.</p>
			<div class="grid">
				<label class="field">
					<span>For</span>
					<select bind:value={newType}>
						<option value="task">Every record type</option>
						{#each lifecycle.types as t (t.type)}<option value={t.type}>{t.label} records</option>{/each}
					</select>
				</label>
				<label class="field">
					<span>App</span>
					<select bind:value={newApp}>{#each apps as a (a)}<option value={a}>{a}</option>{/each}</select>
				</label>
				<label class="field">
					<span>Name</span>
					<input bind:value={newName} placeholder="escalate-p1" pattern={'[a-z][a-z0-9\\-]{1,62}'} title="Lowercase letters, digits and hyphens" required />
				</label>
			</div>
			<div><button class="btn primary" disabled={!newName.trim() || !newApp}>Create rule</button></div>
		</form>
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 52rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	h2 {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		font: 650 1.0625rem/1.3 var(--font-display);
		margin-bottom: 0.4rem;
	}
	h2 .app {
		font: 500 0.75rem/1 var(--font-mono);
		color: var(--ink-2);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
	section {
		margin-bottom: 1.25rem;
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.rows li {
		border-bottom: 1px solid var(--rule);
	}
	.rows a {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.25rem 0.75rem;
		padding: 0.65rem 0.25rem;
		color: var(--ink);
		text-decoration: none;
	}
	.rows a:hover .name {
		text-decoration: underline;
	}
	.name {
		font: 600 0.875rem/1.3 var(--font-mono);
	}
	.rows .meta {
		margin-left: auto;
	}
	.meta,
	.hint,
	.msg {
		color: var(--ink-2);
		font-size: 0.875rem;
	}
	.badge {
		padding: 0 0.4rem;
		border-radius: 4px;
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.75rem;
		font-weight: 600;
	}
	.new {
		display: grid;
		gap: 0.75rem;
		padding-top: 1.25rem;
		border-top: 1px solid var(--rule);
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(12rem, 1fr));
		gap: 0.75rem;
	}
	.field {
		display: grid;
		gap: 0.3rem;
	}
	.field span {
		font-size: 0.875rem;
		font-weight: 600;
	}
	.field input,
	.field select {
		min-height: 2.25rem;
		padding: 0.4rem 0.6rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
		font: inherit;
	}
	.error {
		color: var(--red);
		font-weight: 600;
	}
</style>
