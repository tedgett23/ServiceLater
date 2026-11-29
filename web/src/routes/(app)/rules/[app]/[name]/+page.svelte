<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import RuleForm from '$lib/components/RuleForm.svelte';
	import YamlEditor from '$lib/components/YamlEditor.svelte';
	import { recordConditionFields } from '$lib/conditionFields';
	import { when as whenText } from '$lib/format';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import { blankRule, type Rule, type RuleDef, type RuleEditorInfo } from '$lib/rules';
	import { can, P, type Group } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	let { data } = $props();
	const canEdit = $derived(can(data.user, P.rulesEdit));
	const canScript = $derived(can(data.user, P.scriptsEdit));
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
	const newType = $derived(page.url.searchParams.get('new'));

	let info = $state<RuleEditorInfo | null>(null);
	let def = $state<RuleDef | null>(null);
	let rule = $state<Rule | null>(null);
	let yaml = $state('');
	let tab = $state<'form' | 'yaml'>('form');
	let groups = $state<Group[]>([]);
	let loadError = $state('');
	let saving = $state(false);
	let error = $state('');
	let problems = $state<string[]>([]);
	let confirmingReset = $state(false);
	let switching = $state(false);
	/** The last check: null while one is due, else whether it compiles and why not. */
	let check = $state<{ ok: boolean; problems: string[] } | null>(null);
	/** What was last saved (or loaded), to tell whether there is anything to save. */
	let savedRule = $state('');
	let savedYaml = $state('');
	let version = $state(0);

	const isNew = $derived(!def);
	const dirty = $derived(!!rule && (tab === 'form' ? JSON.stringify(rule) !== savedRule : yaml !== savedYaml));

	onMount(async () => {
		try {
			const [i, g] = await Promise.all([
				api<RuleEditorInfo>(`/api/v1/rules/${app}`),
				api<{ items: Group[] }>('/api/v1/groups'),
				lifecycle.ensure()
			]);
			info = i;
			groups = g.items;
			try {
				take(await api<RuleDef>(`/api/v1/rules/${app}/${name}`));
			} catch (e) {
				if (!(e instanceof ApiError && e.status === 404 && newType !== null && canEdit)) throw e;
				rule = blankRule(name, newType || 'incident');
				savedRule = '';
				yaml = '';
			}
		} catch (e) {
			loadError = e instanceof ApiError && e.status === 404 ? `${app} has no rule ${name}.` : e instanceof Error ? e.message : 'The rule could not be loaded.';
		}
	});

	function take(d: RuleDef) {
		def = d;
		rule = d.rule;
		yaml = d.yaml;
		savedRule = JSON.stringify(d.rule);
		savedYaml = d.yaml;
		version++;
	}

	// The record type's form gives the fields conditions can test and set can change.
	$effect(() => {
		const t = rule?.record_type;
		if (t) void forms.ensure(t).catch(() => {});
	});
	const condFields = $derived(rule ? recordConditionFields(rule.record_type, groups) : []);

	// Checked as it is changed: the same compile a save makes, changing nothing.
	let timer: ReturnType<typeof setTimeout> | undefined;
	let asked = 0;
	$effect(() => {
		if (!canEdit || !rule) return;
		const body = tab === 'form' ? { rule: $state.snapshot(rule) } : { yaml };
		JSON.stringify(body); // read every part of it, so any change checks again
		untrack(() => {
			check = null;
			clearTimeout(timer);
			timer = setTimeout(async () => {
				const n = ++asked;
				try {
					await api(`/api/v1/rules/${app}/${name}/check`, { method: 'POST', body });
					if (n === asked) check = { ok: true, problems: [] };
				} catch (e) {
					if (n !== asked) return;
					const p = e instanceof ApiError ? ((e.body as { problems?: string[] })?.problems ?? [e.message]) : [];
					check = { ok: false, problems: p.slice(0, 20) };
				}
			}, 600);
		});
	});

	async function show(next: 'form' | 'yaml') {
		if (next === tab || !rule) return;
		switching = true;
		error = '';
		try {
			if (next === 'yaml') {
				yaml = (await api<{ yaml: string }>('/api/v1/rules/convert', { method: 'POST', body: { rule: $state.snapshot(rule) } })).yaml;
				if (JSON.stringify(rule) === savedRule) savedYaml = yaml; // only reformatted: nothing to save
			} else {
				const r = (await api<{ rule: Rule }>('/api/v1/rules/convert', { method: 'POST', body: { yaml } })).rule;
				r.name = name;
				rule = r;
				if (yaml === savedYaml) savedRule = JSON.stringify(r);
			}
			tab = next;
		} catch (e) {
			error = next === 'form' ? `The form cannot show this YAML: ${e instanceof Error ? e.message : ''}` : e instanceof Error ? e.message : 'That did not work';
		} finally {
			switching = false;
		}
	}

	async function save() {
		if (!rule) return;
		saving = true;
		error = '';
		problems = [];
		try {
			const body = tab === 'form' ? { rule: $state.snapshot(rule) } : { yaml };
			take(await api<RuleDef>(`/api/v1/rules/${app}/${name}`, { method: 'PUT', body }));
			ui.announce = `${name} saved`;
			if (newType !== null) void goto(`/rules/${app}/${name}`, { replaceState: true });
		} catch (e) {
			error = e instanceof Error ? e.message : 'It was not saved';
			if (e instanceof ApiError) problems = ((e.body as { problems?: string[] })?.problems ?? []).slice(0, 20);
		} finally {
			saving = false;
		}
	}

	async function reset() {
		saving = true;
		error = '';
		try {
			const after = await api<RuleDef | undefined>(`/api/v1/rules/${app}/${name}/edits`, { method: 'DELETE' });
			if (!after) {
				void goto('/rules');
				return;
			}
			take(after);
			ui.announce = 'Changes undone';
		} catch (e) {
			error = e instanceof Error ? e.message : 'That did not work';
		} finally {
			saving = false;
			confirmingReset = false;
		}
	}
</script>

<svelte:head><title>{name} – Rules – ServiceLater</title></svelte:head>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href="/rules">Rules</a></li>
			<li>{app}</li>
			<li aria-current="page">{name}</li>
		</ol>
	</nav>
	{#if loadError}
		<p class="error" role="alert">{loadError}</p>
	{:else if rule && info}
		<div class="top">
			<div>
				<h1>{name}</h1>
				<p class="lede">
					A rule of {app}.
					{#if isNew}Not saved yet.{:else if def?.edited}{def.shipped ? 'Edited here' : 'Added here'}{def.edited_by ? ` by ${def.edited_by}` : ''}{def.edited_at
							? ` on ${whenText(def.edited_at)}`
							: ''}.{:else}As the app ships it.{/if}
				</p>
			</div>
			{#if canEdit}
				<div class="actions">
					{#if dirty}<span class="pill">Unsaved changes</span>{/if}
					{#if def?.edited}
						{#if confirmingReset}
							<span class="confirm" role="group" aria-label="Undo the changes made here?">
								<button type="button" class="btn danger" disabled={saving} onclick={reset}>{def.shipped ? 'Undo changes' : 'Remove the rule'}</button>
								<button type="button" class="btn" onclick={() => (confirmingReset = false)}>Keep it</button>
							</span>
						{:else}
							<button type="button" class="btn" onclick={() => (confirmingReset = true)}>{def.shipped ? 'Undo the changes made here' : 'Remove this rule'}</button>
						{/if}
					{/if}
					<button type="button" class="btn primary" disabled={saving || (!dirty && !isNew)} onclick={save}>{saving ? 'Saving…' : 'Save'}</button>
				</div>
			{/if}
		</div>

		<div class="bar">
			<div class="segmented" role="group" aria-label="Show the rule as">
				<button type="button" aria-pressed={tab === 'form'} disabled={switching} onclick={() => show('form')}>Form</button>
				<button type="button" aria-pressed={tab === 'yaml'} disabled={switching} onclick={() => show('yaml')}>YAML</button>
			</div>
			{#if canEdit}
				<span class="status" role="status">
					{#if check === null}Checking…{:else if check.ok}<span class="good">Compiles</span>{:else}<span class="bad">{check.problems.length} problem{check.problems.length === 1 ? '' : 's'}</span>{/if}
				</span>
			{/if}
		</div>

		{#if error}
			<div class="error" role="alert">
				<p>{error}</p>
				{#if problems.length}<ul>{#each problems as p, i (i)}<li>{p}</li>{/each}</ul>{/if}
			</div>
		{/if}
		{#if check && !check.ok && !error}
			<ul class="problems" aria-label="Problems">{#each check.problems as p, i (i)}<li>{p}</li>{/each}</ul>
		{/if}

		{#if tab === 'form'}
			{#key version}
				<RuleForm bind:rule {info} {groups} {condFields} readonly={!canEdit} {canScript} />
			{/key}
		{:else}
			<YamlEditor value={yaml} readonly={!canEdit} label="Rule {name} as YAML" onchange={(t) => (yaml = t)} />
			{#if def?.shipped && def.shipped_yaml}
				<details>
					<summary>What {app} ships</summary>
					<pre class="shipped">{def.shipped_yaml}</pre>
				</details>
			{/if}
		{/if}
		{#if !canEdit}<p class="hint">Changing a rule needs the rules:edit permission.</p>{/if}
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 56rem;
		display: grid;
		gap: 0.9rem;
		align-content: start;
	}
	.top {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 0.75rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-mono);
	}
	.lede {
		color: var(--ink-2);
		margin-top: 0.2rem;
	}
	.actions {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.confirm {
		display: flex;
		gap: 0.4rem;
	}
	.pill {
		padding: 0.1rem 0.5rem;
		border-radius: 999px;
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.8125rem;
		font-weight: 600;
	}
	.bar {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding-bottom: 0.75rem;
		border-bottom: 1px solid var(--rule);
	}
	.status {
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	.good {
		color: var(--green);
		font-weight: 600;
	}
	.bad {
		color: var(--red);
		font-weight: 600;
	}
	.problems {
		margin: 0;
		padding: 0.6rem 0.75rem 0.6rem 1.75rem;
		border: 1px solid var(--red);
		border-radius: var(--radius);
		font-size: 0.875rem;
	}
	.shipped {
		margin: 0.5rem 0 0;
		padding: 0.6rem 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		font: 0.8125rem/1.5 var(--font-mono);
		overflow-x: auto;
	}
	summary {
		cursor: pointer;
		font-size: 0.875rem;
		font-weight: 600;
	}
	.hint {
		color: var(--ink-2);
		font-size: 0.875rem;
	}
	.error {
		color: var(--red);
		font-weight: 600;
	}
	.crumbs ol {
		display: flex;
		gap: 0.4rem;
		list-style: none;
		margin: 0;
		padding: 0;
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	.crumbs li + li::before {
		content: '/';
		margin-right: 0.4rem;
	}
</style>
