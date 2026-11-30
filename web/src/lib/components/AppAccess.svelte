<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import { session } from '$lib/session.svelte';
	import { can, P } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	/**
	 * Who sees a custom app's records (docs/apps-platform.md §9.6): only the roles an admin picks (admins, until then),
	 * or everyone whose role works every record type. Per app. People granted a permission that names one of its types
	 * (usually the app's own roles) see it either way. Changing it needs roles:manage.
	 */
	let { app }: { app: string } = $props();

	type Access = { app: string; types: { type: string; plural: string }[]; visibility: 'roles' | 'everyone'; roles: string[]; set: boolean };
	let access = $state<Access | null>(null);
	let roles = $state<{ name: string; label: string }[]>([]);
	let visibility = $state<'roles' | 'everyone'>('roles');
	let chosen = $state<string[]>([]);
	let saving = $state(false);
	let error = $state('');
	const mayChange = $derived(can(session.user, P.rolesManage));

	function take(a: Access) {
		access = a;
		visibility = a.visibility;
		chosen = [...a.roles];
	}

	onMount(async () => {
		try {
			const [a, r] = await Promise.all([
				api<Access>(`/api/v1/apps/${app}/record-access`),
				api<{ items: { name: string; label: string }[] }>('/api/v1/roles').catch(() => ({ items: [] }))
			]);
			take(a);
			roles = r.items;
		} catch {
			access = null;
		}
	});

	const dirty = $derived(!!access && (visibility !== access.visibility || (visibility === 'roles' && [...chosen].sort().join() !== [...access.roles].sort().join())));

	async function save(e: Event) {
		e.preventDefault();
		saving = true;
		error = '';
		try {
			take(await api<Access>(`/api/v1/apps/${app}/record-access`, { method: 'PUT', body: { visibility, roles: visibility === 'roles' ? chosen : [] } }));
			ui.announce = `Who sees ${app}'s records saved`;
		} catch (err) {
			error = err instanceof ApiError || err instanceof Error ? err.message : 'It did not save';
		} finally {
			saving = false;
		}
	}
	const typeList = $derived(access ? access.types.map((t) => t.plural).join(', ') : '');
</script>

{#if access && access.types.length}
	<form class="access" aria-label="Who sees {app}'s records" onsubmit={save}>
		<fieldset disabled={!mayChange}>
			<legend>Who sees its records ({typeList})</legend>
			<label class="check">
				<input type="radio" name="vis-{app}" value="roles" bind:group={visibility} />
				<span>Only these roles</span>
			</label>
			{#if visibility === 'roles'}
				<div class="roles">
					{#each roles as r (r.name)}
						<label class="check">
							<input
								type="checkbox"
								checked={chosen.includes(r.name)}
								onchange={(e) => (chosen = e.currentTarget.checked ? [...chosen, r.name] : chosen.filter((x) => x !== r.name))}
							/>
							{r.label}
						</label>
					{/each}
				</div>
			{/if}
			<label class="check">
				<input type="radio" name="vis-{app}" value="everyone" bind:group={visibility} />
				<span>Everyone whose role works every record type (agents and admins)</span>
			</label>
			<p class="hint">
				People given a role that names one of its record types (such as the app's own roles) see them either way. Requesters always
				see their own.{#if !access.set} Until this is chosen, only admins do.{/if}
				{#if !mayChange} Changing it needs the roles:manage permission.{/if}
			</p>
			{#if error}<p class="error" role="alert">{error}</p>{/if}
			{#if mayChange}
				<div><button class="btn" disabled={!dirty || saving || (visibility === 'roles' && chosen.length === 0)}>{saving ? 'Saving…' : 'Save'}</button></div>
			{/if}
		</fieldset>
	</form>
{/if}

<style>
	.access {
		margin-top: 0.6rem;
		padding-top: 0.6rem;
		border-top: 1px dashed var(--rule);
	}
	fieldset {
		display: grid;
		gap: 0.4rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	legend {
		float: left;
		padding: 0;
		font-size: 0.875rem;
		font-weight: 600;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.875rem;
	}
	.roles {
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem 1rem;
		padding-left: 1.6rem;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	.error {
		margin: 0;
		color: var(--red);
		font-weight: 600;
		font-size: 0.875rem;
	}
</style>
