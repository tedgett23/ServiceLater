<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import { organizations } from '$lib/organizations.svelte';
	import type { Organization } from '$lib/types';

	let loading = $state(true);
	let error = $state('');
	let name = $state('');
	let creating = $state(false);
	let createError = $state('');

	onMount(async () => {
		try {
			await organizations.reload();
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load organizations';
		} finally {
			loading = false;
		}
	});

	async function create(e: Event) {
		e.preventDefault();
		if (!name.trim() || creating) return;
		creating = true;
		createError = '';
		try {
			const o = await api<Organization>('/api/v1/organizations', { method: 'POST', body: { name: name.trim() } });
			name = '';
			await organizations.reload();
			await goto(`/admin/organizations/${o.id}`);
		} catch (err) {
			createError = err instanceof Error ? err.message : 'Could not add the organization';
		} finally {
			creating = false;
		}
	}

	const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
</script>

<svelte:head><title>Organizations – ServiceLater</title></svelte:head>

<div class="page">
	<h1>Organizations</h1>
	<p class="lede">
		Your customers. People and groups in an organization see only its people and groups, and your own staff; a record
		takes its requester’s organization. People and groups in none are your own.
	</p>

	{#if error}
		<p class="msg" role="alert">{error}</p>
	{:else if !loading && organizations.list.length === 0}
		<p class="msg">No organizations: everyone is your own. Add one when you work for customers.</p>
	{/if}

	<ul class="orgs">
		{#each organizations.list as o (o.id)}
			<li>
				<a href="/admin/organizations/{o.id}">
					<span class="name">{o.name}</span>
					<span class="count">{count(o.people, 'person', 'people')} · {count(o.groups, 'group', 'groups')}</span>
				</a>
			</li>
		{/each}
	</ul>

	<form class="create" onsubmit={create}>
		<h2>New organization</h2>
		<label class="field">
			<span>Name</span>
			<input bind:value={name} maxlength="200" required />
		</label>
		{#if createError}<p class="error" role="alert">{createError}</p>{/if}
		<div><button class="btn primary" disabled={!name.trim() || creating}>Add organization</button></div>
	</form>
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 44rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	h2 {
		font: 650 1.0625rem/1.3 var(--font-display);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
	.orgs {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.orgs li {
		border-bottom: 1px solid var(--rule);
	}
	.orgs a {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		column-gap: 1rem;
		padding: 0.75rem 0.25rem;
		color: var(--ink);
		text-decoration: none;
	}
	.orgs a:hover .name {
		text-decoration: underline;
	}
	.name {
		font-weight: 700;
		overflow-wrap: anywhere;
	}
	.count {
		color: var(--ink-2);
		font-size: 0.875rem;
		white-space: nowrap;
	}
	.create {
		display: grid;
		gap: 0.75rem;
		margin-top: 2rem;
		padding-top: 1.25rem;
		border-top: 1px solid var(--rule);
	}
	.msg {
		padding: 0.5rem 0;
		color: var(--ink-2);
	}
	.error {
		padding: 0.5rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
		color: var(--red);
		font-weight: 600;
		font-size: 0.9rem;
	}
</style>
