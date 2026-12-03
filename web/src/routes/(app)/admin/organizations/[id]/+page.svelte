<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import FieldInput from '$lib/components/FieldInput.svelte';
	import { organizations } from '$lib/organizations.svelte';
	import { can, P, roleLabel, type FieldValue, type OrganizationDetail, type PersonFieldSet } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	let { data } = $props();

	let org = $state<OrganizationDetail | null>(null);
	let loadError = $state('');
	let error = $state('');
	let busy = $state(false);
	let name = $state('');
	let confirmingDelete = $state(false);
	let sets = $state<PersonFieldSet[]>([]);

	async function load() {
		try {
			org = await api<OrganizationDetail>(`/api/v1/organizations/${page.params.id}`);
			name = org.name;
			loadError = '';
		} catch (e) {
			loadError = e instanceof ApiError && e.status === 404 ? 'That organization does not exist.' : 'Could not load this organization.';
		}
	}

	onMount(() => {
		void load();
		void api<PersonFieldSet[]>('/api/v1/organizations/fields')
			.then((s) => (sets = s))
			.catch(() => {});
	});

	async function act(request: () => Promise<unknown>, done: string) {
		busy = true;
		error = '';
		try {
			await request();
			await load();
			void organizations.reload().catch(() => {});
			ui.announce = done;
			return true;
		} catch (e) {
			error = e instanceof Error ? e.message : 'That change didn’t save';
			return false;
		} finally {
			busy = false;
		}
	}
	const patch = (body: Record<string, unknown>, done: string) =>
		act(() => api(`/api/v1/organizations/${page.params.id}`, { method: 'PATCH', body }), done);

	function rename(e: Event) {
		e.preventDefault();
		if (org && name.trim() && name.trim() !== org.name) void patch({ name: name.trim() }, 'Renamed');
	}
	function saveField(label: string, fieldName: string, v: FieldValue | null) {
		void patch({ fields: { [fieldName]: v === '' ? null : v } }, v === null || v === '' ? `${label} cleared` : `${label} saved`);
	}

	async function destroy() {
		busy = true;
		error = '';
		try {
			await api(`/api/v1/organizations/${page.params.id}`, { method: 'DELETE' });
			void organizations.reload().catch(() => {});
			ui.announce = 'Organization removed';
			await goto('/admin/organizations');
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not remove it';
			confirmingDelete = false;
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{org ? org.name : 'Organization'} – ServiceLater</title></svelte:head>

<div class="page">
	<a class="back" href="/admin/organizations">
		<svg viewBox="0 0 8 12" width="8" height="12" aria-hidden="true"><path d="M6 1 1.5 6 6 11" fill="none" stroke="currentColor" stroke-width="2" /></svg>
		Organizations
	</a>

	{#if loadError}
		<p class="msg" role="alert">{loadError}</p>
	{:else if org}
		<h1>{org.name}</h1>
		<p class="lede">Its people and groups see one another and your own staff, never another organization’s.</p>
		{#if error}<p class="error" role="alert">{error}</p>{/if}

		<form class="block" onsubmit={rename} aria-labelledby="details-h">
			<h2 id="details-h">Details</h2>
			<label class="field">
				<span>Name</span>
				<input bind:value={name} maxlength="200" required />
			</label>
			<div><button class="btn primary" disabled={!name.trim() || name.trim() === org.name || busy}>Save</button></div>
		</form>

		{#each sets as set (`${set.app}/${set.name}`)}
			<section class="block" aria-labelledby="of-{set.app}-{set.name}">
				<h2 id="of-{set.app}-{set.name}">{set.section}</h2>
				<div class="ofields">
					{#each set.fields as f (f.name)}
						<div class="field ofield" class:wide={f.type === 'textarea'}>
							<label for="of-{f.name}">{f.label}</label>
							<FieldInput
								field={{ ...f, core: false }}
								value={org.fields?.[f.name] ?? null}
								id="of-{f.name}"
								disabled={busy}
								labels={org.ref_labels}
								onchange={(v) => saveField(f.label, f.name, v)}
							/>
						</div>
					{/each}
				</div>
			</section>
		{/each}

		<section class="block" aria-labelledby="people-h">
			<h2 id="people-h">People</h2>
			{#if !can(data.user, P.usersRead)}
				<p class="msg">Seeing who belongs to it needs the users:read permission.</p>
			{:else if org.members.length === 0}
				<p class="msg">Nobody yet. Put someone in it from their page under <a href="/admin/users">Users</a>.</p>
			{:else}
				<ul class="list">
					{#each org.members as m (m.id)}
						<li>
							{#if can(data.user, P.usersManage)}<a href="/admin/users/{m.id}">{m.name}</a>{:else}<span class="who">{m.name}</span>{/if}
							<span class="meta">{m.email} · {roleLabel[m.role]}{m.deactivated_at ? ' · deactivated' : ''}</span>
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="block" aria-labelledby="ogroups-h">
			<h2 id="ogroups-h">Groups</h2>
			{#if org.group_list.length === 0}
				<p class="msg">No groups. Put one in it from its page under <a href="/admin/groups">Groups</a>.</p>
			{:else}
				<ul class="list">
					{#each org.group_list as g (g.id)}
						<li>
							{#if can(data.user, P.groupsManage)}<a href="/admin/groups/{g.id}">{g.name}</a>{:else}<span class="who">{g.name}</span>{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</section>

		<section class="block" aria-labelledby="delete-h">
			<h2 id="delete-h">Remove</h2>
			<p class="hint">Only an organization nobody, no group and no record belongs to can be removed.</p>
			{#if confirmingDelete}
				<div class="row">
					<button class="btn reject" onclick={destroy} disabled={busy}>Remove {org.name}</button>
					<button class="btn" onclick={() => (confirmingDelete = false)} disabled={busy}>Keep it</button>
				</div>
			{:else}
				<div><button class="btn reject" onclick={() => (confirmingDelete = true)} disabled={busy}>Remove…</button></div>
			{/if}
		</section>
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 44rem;
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		margin-bottom: 0.75rem;
		font-weight: 600;
		text-decoration: none;
	}
	h1 {
		font: 650 1.5rem/1.3 var(--font-display);
		overflow-wrap: anywhere;
	}
	h2 {
		font: 650 1.0625rem/1.3 var(--font-display);
	}
	.lede {
		margin-top: 0.25rem;
		color: var(--ink-2);
	}
	.block {
		display: grid;
		gap: 0.75rem;
		margin-top: 1.5rem;
		padding-top: 1.25rem;
		border-top: 1px solid var(--rule);
	}
	.ofields {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(16rem, 1fr));
		gap: 0.75rem 1rem;
	}
	.ofield {
		display: grid;
		gap: 0.3rem;
		align-content: start;
	}
	.ofield.wide {
		grid-column: 1 / -1;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.list li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.25rem 0.75rem;
		padding: 0.45rem 0;
		border-bottom: 1px solid var(--rule);
	}
	.list a,
	.who {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.meta {
		color: var(--ink-2);
		font-size: 0.85rem;
		overflow-wrap: anywhere;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.hint,
	.msg {
		color: var(--ink-2);
		font-size: 0.9rem;
	}
	.btn.reject {
		color: var(--red);
	}
	.error {
		margin-top: 1rem;
		padding: 0.6rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
		color: var(--red);
		font-weight: 600;
		font-size: 0.9rem;
	}
</style>
