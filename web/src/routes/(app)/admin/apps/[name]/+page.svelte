<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, download } from '$lib/api';
	import { appKinds } from '$lib/appKinds';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import ManifestForm, { type ManifestDef } from '$lib/components/ManifestForm.svelte';
	import { can, P, type PermissionInfo } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	/**
	 * One app (Admin → Apps → an app): its manifest in the definition editor (Form and YAML), everything it defines with
	 * a link to each one's editor and to make more in it, and a download of the whole app as a .zip with this instance's
	 * changes folded in, to install on another instance or keep in a repository.
	 */
	let { data } = $props();
	const name = $derived(page.params.name ?? '');

	type AppDetail = {
		version: string;
		first_party: boolean;
		items: { kind: string; name: string; edited: boolean }[];
	};
	let app = $state<AppDetail | null>(null);
	let installed = $state<string[]>([]);
	let catalog = $state<PermissionInfo[]>([]);
	let downloading = $state(false);
	let downloadError = $state('');

	async function load() {
		const [a, list, perms] = await Promise.all([
			api<AppDetail>(`/api/v1/apps/${encodeURIComponent(name)}`),
			api<{ items: { name: string }[] }>('/api/v1/apps'),
			api<{ items: PermissionInfo[] }>('/api/v1/permissions')
		]);
		app = a;
		installed = list.items.map((x) => x.name);
		catalog = perms.items;
	}
	onMount(load);

	const groups = $derived(
		appKinds.map((k) => ({ ...k, items: (app?.items ?? []).filter((d) => d.kind === k.kind).sort((x, y) => x.name.localeCompare(y.name)) }))
	);
	const canEdit = $derived(can(data.user, P.appsManage) && !!app && !app.first_party);

	async function save() {
		downloading = true;
		downloadError = '';
		try {
			await download(`/api/v1/apps/${encodeURIComponent(name)}/download`, `${name}.zip`);
			ui.announce = `${name} downloaded`;
		} catch (e) {
			downloadError = e instanceof Error ? e.message : 'It did not download';
		} finally {
			downloading = false;
		}
	}
</script>

<svelte:head><title>{name} – Apps – ServiceLater</title></svelte:head>

{#key name}
	<DefinitionEditor
		kind="app"
		app={name}
		{name}
		noun="manifest"
		list={{ href: '/admin/apps', label: 'Apps' }}
		path="/api/v1/apps/{encodeURIComponent(name)}/manifest"
		convertPath="/api/v1/apps/manifest/convert"
		about={app ? `Version ${app.version}.${app.first_party ? ' Comes with ServiceLater: it changes by upgrading ServiceLater, and by edits to what it defines.' : ''}` : ''}
		{canEdit}
		permission="apps:manage"
	>
		{#snippet form({ value, readonly }: { value: ManifestDef; readonly: boolean; options: unknown })}
			<ManifestForm {value} {readonly} apps={installed} {catalog} />
		{/snippet}
		{#snippet after()}
			<section class="defines" aria-labelledby="defines-h">
				<div class="head">
					<h2 id="defines-h">What it defines</h2>
					<button type="button" class="btn" disabled={downloading} onclick={save}>{downloading ? 'Packing…' : 'Download as .zip'}</button>
				</div>
				<p class="hint">
					The download is the whole app with the changes made here folded in, as <code>servicelater app pack</code> writes it: install it on
					another instance from Admin → Apps, or keep it in a repository.
				</p>
				{#if downloadError}<p class="error" role="alert">{downloadError}</p>{/if}
				<div class="kinds">
					{#each groups as g (g.kind)}
						{#if g.items.length || (g.add && canEdit)}
							<div class="kind">
								<h3>{g.label}</h3>
								<ul>
									{#each g.items as d (d.name)}
										<li>
											<a href={g.href(name, d.name)}>{d.name}</a>
											{#if d.edited}<span class="badge">Changed here</span>{/if}
										</li>
									{/each}
								</ul>
								{#if g.add && canEdit}<a class="add" href={g.add(name)} aria-label="Add to {g.label}">+ Add</a>{/if}
							</div>
						{/if}
					{/each}
				</div>
			</section>
		{/snippet}
	</DefinitionEditor>
{/key}

<style>
	.defines {
		margin-top: 2rem;
		padding-top: 1.25rem;
		border-top: 1px solid var(--rule);
		display: grid;
		gap: 0.75rem;
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}
	h2 {
		font: 650 1rem/1.3 var(--font-display);
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.error {
		color: var(--red);
		margin: 0;
	}
	.kinds {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
		gap: 0.75rem;
	}
	.kind {
		padding: 0.6rem 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--surface);
		display: grid;
		gap: 0.35rem;
		align-content: start;
	}
	h3 {
		font-size: 0.8125rem;
		font-weight: 650;
		color: var(--ink-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.2rem;
	}
	li {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		font-size: 0.875rem;
	}
	li a {
		color: var(--ink);
		font-family: var(--font-mono);
		font-size: 0.8125rem;
	}
	.badge {
		padding: 0 0.35rem;
		border-radius: 5px;
		background: var(--marker-soft);
		color: var(--marker-ink);
		font-size: 0.7rem;
		font-weight: 650;
	}
	.add {
		justify-self: start;
		color: var(--blue);
		font-weight: 600;
		font-size: 0.8125rem;
		text-decoration: none;
	}
</style>
