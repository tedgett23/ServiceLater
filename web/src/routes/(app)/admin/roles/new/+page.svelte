<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api';
	import RoleEditor from '$lib/components/RoleEditor.svelte';
	import type { PermissionInfo, RoleInfo } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	let apps = $state<string[]>([]);
	let catalog = $state<PermissionInfo[]>([]);
	let ready = $state(false);
	onMount(async () => {
		const [roles, perms] = await Promise.all([
			api<{ items: RoleInfo[]; apps: string[] }>('/api/v1/roles'),
			api<{ items: PermissionInfo[] }>('/api/v1/permissions')
		]);
		apps = roles.apps;
		catalog = perms.items;
		ready = true;
	});
</script>

<svelte:head><title>New role – ServiceLater</title></svelte:head>

<div class="page">
	<a class="back" href="/admin/roles">Roles</a>
	<h1>New role</h1>
	<p class="lede">A set of permissions to grant to people or groups, kept with the app you choose.</p>
	{#if ready}
		<RoleEditor
			{apps}
			{catalog}
			onsaved={(r) => {
				ui.announce = `${r.label} made`;
				void goto(`/admin/roles/${r.name}`);
			}}
			oncancel={() => goto('/admin/roles')}
		/>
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
		display: inline-block;
		margin-bottom: 0.75rem;
		font-weight: 600;
		text-decoration: none;
	}
	h1 {
		font: 650 1.5rem/1.3 var(--font-display);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
	}
</style>
