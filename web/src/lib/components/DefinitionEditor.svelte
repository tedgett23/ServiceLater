<script lang="ts" generics="T">
	import { onMount, untrack, type Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError } from '$lib/api';
	import YamlEditor from '$lib/components/YamlEditor.svelte';
	import { definitionPath, definitionsPath, listDefinitions, type Definition, type DefinitionBody } from '$lib/definitions';
	import { when as whenText } from '$lib/format';
	import { ui } from '$lib/ui.svelte';

	/**
	 * The page every definition editor shares (lifecycles, roles, notification templates…): its name and where it comes
	 * from, Form and YAML views, a check as it is changed (the same compile a save makes), Save, and undoing the edits
	 * made here. The kind gives only its form, which changes `value` in place. A definition the app does not have yet
	 * starts from `blank` (a new one), and is created in the app on its first save.
	 */
	let {
		kind,
		app,
		name,
		noun,
		list,
		title,
		canEdit,
		permission,
		blank = null,
		path: itemPath = '',
		convertPath = '',
		about = '',
		form,
		after
	}: {
		kind: string;
		app: string;
		name: string;
		/** What it is, in a sentence: "lifecycle", "notification template". */
		noun: string;
		/** The list it belongs to, for the breadcrumb and after removing one made here. */
		list: { href: string; label: string };
		/** Its heading, from the definition once it is loaded (its label), else the name. */
		title?: (value: T) => string;
		canEdit: boolean;
		/** The permission changing it needs, said when the reader lacks it. */
		permission: string;
		/** The definition a new one starts as (given the kind's options), or null when one cannot be made here. */
		blank?: ((options: unknown) => T) | null;
		/** The kind's form; `options` are what it offers that only the server knows (Definition.options). */
		form: Snippet<[{ value: T; readonly: boolean; options: unknown }]>;
		/** Where it is read, saved (PUT) and checked (/check), when not /definitions/{kind}/{app}/{name} (an app's manifest). */
		path?: string;
		/** Where the form's structure is written as YAML, when not /definitions/{kind}/convert. */
		convertPath?: string;
		/** The line under the heading, instead of where it comes from. */
		about?: string;
		/** More of the page, after the form (what an app defines). */
		after?: Snippet;
	} = $props();

	let def = $state<Definition<T> | null>(null);
	let value = $state<T | null>(null);
	let options = $state<unknown>(null);
	let yaml = $state('');
	let tab = $state<'form' | 'yaml'>('form');
	let loadError = $state('');
	let saving = $state(false);
	let switching = $state(false);
	let error = $state('');
	let problems = $state<string[]>([]);
	let confirmingReset = $state(false);
	/** The last check: null while one is due, else whether it compiles and why not. */
	let check = $state<{ ok: boolean; problems: string[] } | null>(null);
	/** What was last saved or loaded, to tell whether there is anything to save. */
	let saved = $state('');
	let savedYaml = $state('');
	/** Bumped when the form must start again from value (loaded, saved, or read back from YAML). */
	let version = $state(0);

	const path = $derived(itemPath || definitionPath(kind, app, name));
	const isNew = $derived(!def);
	const dirty = $derived(value !== null && (tab === 'form' ? JSON.stringify(value) !== saved : yaml !== savedYaml));
	const problemsOf = (e: unknown) => (e instanceof ApiError ? ((e.body as { problems?: string[] } | undefined)?.problems ?? [e.message]) : [String(e)]);

	function take(d: Definition<T>) {
		def = d;
		value = d.definition;
		options = d.options ?? null;
		yaml = d.yaml;
		saved = JSON.stringify(d.definition);
		savedYaml = d.yaml;
		version++;
	}

	onMount(async () => {
		try {
			take(await api<Definition<T>>(path));
		} catch (e) {
			if (e instanceof ApiError && e.status === 404 && blank && canEdit) {
				options = (await listDefinitions(kind).catch(() => null))?.options ?? null;
				value = blank(options);
				saved = '';
				version++;
			} else {
				loadError = e instanceof ApiError && e.status === 404 ? `${app} has no ${noun} ${name}.` : e instanceof Error ? e.message : `The ${noun} could not be loaded.`;
			}
		}
	});

	const body = (): DefinitionBody<T> => (tab === 'form' ? { definition: $state.snapshot(value) as T } : { yaml });

	// Checked as it is changed: the same compile a save makes, changing nothing.
	let timer: ReturnType<typeof setTimeout> | undefined;
	let asked = 0;
	$effect(() => {
		if (!canEdit || value === null) return;
		const b = body();
		JSON.stringify(b); // read every part of it, so any change checks again
		untrack(() => {
			check = null;
			clearTimeout(timer);
			timer = setTimeout(async () => {
				const n = ++asked;
				try {
					await api(`${path}/check`, { method: 'POST', body: b });
					if (n === asked) check = { ok: true, problems: [] };
				} catch (e) {
					if (n === asked) check = { ok: false, problems: problemsOf(e).slice(0, 20) };
				}
			}, 600);
		});
	});

	async function show(next: 'form' | 'yaml') {
		if (next === tab || value === null) return;
		switching = true;
		error = '';
		try {
			if (next === 'yaml') {
				yaml = (await api<{ yaml: string }>(convertPath || `${definitionsPath(kind)}/convert`, { method: 'POST', body: { name, definition: $state.snapshot(value) } })).yaml;
				if (JSON.stringify(value) === saved) savedYaml = yaml; // only reformatted: nothing to save
			} else {
				const back = await api<{ definition: T }>(`${path}/check`, { method: 'POST', body: { yaml } });
				value = back.definition;
				if (yaml === savedYaml) saved = JSON.stringify(back.definition);
				version++;
			}
			tab = next;
		} catch (e) {
			error = next === 'form' ? `The form cannot show this YAML until it checks: ${problemsOf(e).join('; ')}` : e instanceof Error ? e.message : 'That did not work';
		} finally {
			switching = false;
		}
	}

	async function save() {
		if (value === null) return;
		saving = true;
		error = '';
		problems = [];
		try {
			take(await api<Definition<T>>(path, { method: 'PUT', body: body() }));
			tab = 'form';
			ui.announce = `${noun[0].toUpperCase()}${noun.slice(1)} saved`;
		} catch (e) {
			error = e instanceof Error ? e.message : 'It was not saved';
			problems = problemsOf(e).slice(0, 20);
		} finally {
			saving = false;
		}
	}

	async function reset() {
		saving = true;
		error = '';
		try {
			const after = await api<Definition<T> | undefined>(`${path}/edits`, { method: 'DELETE' });
			if (!after) {
				ui.announce = `${noun[0].toUpperCase()}${noun.slice(1)} removed`;
				void goto(list.href);
				return;
			}
			take(after);
			tab = 'form';
			ui.announce = 'Changes undone';
		} catch (e) {
			error = e instanceof Error ? e.message : 'That did not work';
		} finally {
			saving = false;
			confirmingReset = false;
		}
	}
</script>

<div class="page">
	<nav class="crumbs" aria-label="Breadcrumb">
		<ol>
			<li><a href={list.href}>{list.label}</a></li>
			{#if app !== name}<li>{app}</li>{/if}
			<li aria-current="page">{name}</li>
		</ol>
	</nav>
	{#if loadError}
		<p class="error" role="alert">{loadError}</p>
	{:else if value !== null}
		<div class="top">
			<div>
				<h1>{title ? title(value) : name}</h1>
				<p class="lede">
					{#if about}{about}{:else}
						A {noun} of {app}.
						{#if isNew}Not saved yet.{:else if def?.edited}{def.shipped ? 'Edited here' : 'Added here'}{def.edited_by ? ` by ${def.edited_by}` : ''}{def.edited_at
								? ` on ${whenText(def.edited_at)}`
								: ''}.{:else}As the app ships it.{/if}
					{/if}
				</p>
			</div>
			{#if canEdit}
				<div class="actions">
					{#if dirty}<span class="pill">Unsaved changes</span>{/if}
					{#if def?.edited}
						{#if confirmingReset}
							<span class="confirm" role="group" aria-label="Undo the changes made here?">
								<button type="button" class="btn danger" disabled={saving} onclick={reset}>{def.shipped ? 'Undo changes' : `Remove the ${noun}`}</button>
								<button type="button" class="btn" onclick={() => (confirmingReset = false)}>Keep it</button>
							</span>
						{:else}
							<button type="button" class="btn" onclick={() => (confirmingReset = true)}>{def.shipped ? 'Undo the changes made here' : `Remove this ${noun}`}</button>
						{/if}
					{/if}
					<button type="button" class="btn primary" disabled={saving || (!dirty && !isNew)} onclick={save}>{saving ? 'Saving…' : 'Save'}</button>
				</div>
			{/if}
		</div>

		<div class="bar">
			<div class="segmented" role="group" aria-label="Show the {noun} as">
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
				{@render form({ value, readonly: !canEdit, options })}
			{/key}
		{:else}
			<YamlEditor value={yaml} readonly={!canEdit} label="{noun} {name} as YAML" onchange={(t) => (yaml = t)} />
			{#if def?.override}
				<details>
					<summary>What is kept here (only the change)</summary>
					<pre class="shipped">{def.override}</pre>
				</details>
			{/if}
		{/if}
		{#if !canEdit}<p class="hint">Changing a {noun} needs the {permission} permission.</p>{/if}
		{@render after?.()}
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		box-sizing: border-box;
		padding: 1rem 1.25rem 2rem;
		max-width: 64rem;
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
		font: 650 1.375rem/1.3 var(--font-display);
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
	.danger {
		color: var(--red);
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
	.crumbs li:not(:first-child) {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
	}
</style>
