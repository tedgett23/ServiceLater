<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { PermissionInfo, RoleInfo } from '$lib/types';

	/**
	 * Making or changing a role (PUT /roles/{name}, roles:manage), as an app would ship it: a new one goes in the app
	 * chosen, and edits are kept in that app's studio layer, apart from what the app ships.
	 */
	let {
		role = null,
		apps = [],
		catalog,
		onsaved,
		oncancel
	}: { role?: RoleInfo | null; apps?: string[]; catalog: PermissionInfo[]; onsaved: (r: RoleInfo) => void; oncancel: () => void } = $props();

	// svelte-ignore state_referenced_locally
	let name = $state(role?.name ?? '');
	// svelte-ignore state_referenced_locally
	let app = $state(role?.app ?? (apps.includes('core-itsm') ? 'core-itsm' : (apps[0] ?? '')));
	// svelte-ignore state_referenced_locally
	let label = $state(role?.label ?? '');
	// svelte-ignore state_referenced_locally
	let description = $state(role?.description ?? '');
	// svelte-ignore state_referenced_locally
	let chosen = $state(new Set<string>(role?.permissions ?? []));
	let filter = $state('');
	let problems = $state<string[]>([]);
	let saving = $state(false);
	let nameTouched = $state(false);

	// A new role's name follows its label until someone types one.
	$effect(() => {
		if (!role && !nameTouched)
			name = label
				.trim()
				.toLowerCase()
				.replace(/[^a-z0-9]+/g, '-')
				.replace(/^-+|-+$/g, '')
				.slice(0, 63);
	});

	const groups = $derived.by(() => {
		const f = filter.trim().toLowerCase();
		const shown = catalog.filter((p) => !f || p.name.includes(f) || p.description.toLowerCase().includes(f));
		return [
			{ label: 'Records', items: shown.filter((p) => p.name.startsWith('records:')) },
			{ label: 'Everything else', items: shown.filter((p) => !p.name.startsWith('records:')) }
		].filter((g) => g.items.length);
	});
	function toggle(p: string, on: boolean) {
		const next = new Set(chosen);
		if (on) next.add(p);
		else next.delete(p);
		chosen = next;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		problems = [];
		try {
			const body: Record<string, unknown> = { label, description, permissions: [...chosen] };
			if (!role) body.app = app;
			onsaved(await api<RoleInfo>(`/api/v1/roles/${encodeURIComponent(name)}`, { method: 'PUT', body }));
		} catch (err) {
			const list = err instanceof ApiError ? (err.body as { problems?: string[] } | undefined)?.problems : undefined;
			problems = list?.length ? list : [err instanceof Error ? err.message : 'The role was not saved'];
		} finally {
			saving = false;
		}
	}
</script>

<form class="editor" aria-label={role ? `Edit ${role.label}` : 'New role'} onsubmit={save}>
	{#if problems.length}
		<div class="problems" role="alert">
			<p>It was not saved:</p>
			<ul>
				{#each problems as p, i (i)}<li>{p}</li>{/each}
			</ul>
		</div>
	{/if}
	<div class="two">
		<label class="field">
			<span>Label</span>
			<input bind:value={label} required maxlength="100" placeholder="Night shift" />
		</label>
		<label class="field">
			<span>Name</span>
			<input bind:value={name} disabled={!!role} oninput={() => (nameTouched = true)} pattern="[a-z][a-z0-9-]{'{'}1,62{'}'}" required />
		</label>
	</div>
	{#if !role}
		<div class="field">
			<label for="role-app"><span>App</span></label>
			<select id="role-app" bind:value={app} aria-describedby="role-app-hint">
				{#each apps as a (a)}<option value={a}>{a}</option>{/each}
			</select>
			<small class="hint" id="role-app-hint">The role is kept with this app, as if it shipped it: export-local writes it out with the app's other changes.</small>
		</div>
	{/if}
	<label class="field">
		<span>Description</span>
		<textarea bind:value={description} rows="2" maxlength="1000"></textarea>
	</label>
	<fieldset>
		<legend>What it allows <span class="count">{chosen.size} chosen</span></legend>
		<label class="sr-only" for="perm-filter">Find a permission</label>
		<input id="perm-filter" type="search" bind:value={filter} placeholder="Find a permission…" />
		<div class="perms">
			{#each groups as g (g.label)}
				<h3>{g.label}</h3>
				{#each g.items as p (p.name)}
					<label class="perm">
						<input type="checkbox" checked={chosen.has(p.name)} onchange={(e) => toggle(p.name, e.currentTarget.checked)} />
						<span><code>{p.name}</code> <span class="desc">{p.description}</span></span>
					</label>
				{/each}
			{/each}
		</div>
	</fieldset>
	<div class="row">
		<button type="submit" class="btn primary" disabled={saving || !label.trim() || !chosen.size}>{saving ? 'Saving…' : 'Save role'}</button>
		<button type="button" class="btn" onclick={oncancel}>Cancel</button>
	</div>
</form>

<style>
	.editor {
		display: grid;
		gap: 0.85rem;
	}
	.two {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.field {
		display: grid;
		gap: 0.3rem;
	}
	.field span {
		font-weight: 600;
		font-size: 0.875rem;
	}
	.hint,
	.count {
		color: var(--ink-2);
		font-size: 0.8rem;
		font-weight: 400;
	}
	fieldset {
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		padding: 0.6rem 0.75rem 0.75rem;
		display: grid;
		gap: 0.5rem;
		min-width: 0;
	}
	legend {
		font-weight: 600;
		font-size: 0.875rem;
		padding: 0 0.25rem;
	}
	.perms {
		max-height: 22rem;
		overflow-y: auto;
		display: grid;
		gap: 0.15rem;
	}
	h3 {
		margin: 0.5rem 0 0.15rem;
		font-size: 0.75rem;
		color: var(--ink-2);
	}
	.perm {
		display: flex;
		align-items: flex-start;
		gap: 0.5rem;
		font-size: 0.85rem;
		padding: 0.2rem 0;
	}
	.perm code {
		font-size: 0.78rem;
	}
	.desc {
		color: var(--ink-2);
	}
	.problems {
		padding: 0.55rem 0.75rem;
		border-left: 3px solid var(--red);
		background: var(--raised);
		font-size: 0.875rem;
	}
	.problems p {
		font-weight: 700;
		color: var(--red);
	}
	.problems ul {
		margin: 0.2rem 0 0;
		padding-left: 1.2rem;
	}
	.row {
		display: flex;
		gap: 0.5rem;
	}
	@media (max-width: 40rem) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
