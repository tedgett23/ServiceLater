<script lang="ts">
	import { api } from '$lib/api';
	import { groups } from '$lib/groups.svelte';
	import type { Share, Ticket } from '$lib/types';
	import { ui } from '$lib/ui.svelte';

	/**
	 * The groups a record is shared with (docs/apps-platform.md §9.9): each group's members may read it (see it, comment
	 * publicly) or work it (also change it, move it, be assigned it), and nothing more. Those who work the record's type
	 * share it, change how, and stop sharing it; everyone else who sees it sees the list.
	 */
	let { ticket, canShare, onchange }: { ticket: Ticket; canShare: boolean; onchange: (shares: Share[]) => void } = $props();

	const shares = $derived(ticket.shares ?? []);
	const path = $derived(`/api/v1/tickets/${ticket.id}/shares`);
	const unshared = $derived(groups.list.filter((g) => !shares.some((s) => s.group_id === g.id)));
	let adding = $state(false);
	let groupId = $state('');
	let access = $state<'read' | 'work'>('read');
	let busy = $state(false);
	let error = $state('');
	$effect(() => {
		if (canShare) void groups.ensure();
	});

	const accessLabel = { read: 'Can read', work: 'Can work' };

	async function put(group: string, how: 'read' | 'work', name: string) {
		busy = true;
		error = '';
		try {
			const r = await api<{ items: Share[] }>(`${path}/${group}`, { method: 'PUT', body: { access: how } });
			onchange(r.items);
			ui.announce = `Shared with ${name}: ${accessLabel[how].toLowerCase()}`;
			return true;
		} catch (e) {
			error = e instanceof Error ? e.message : 'It was not shared';
			return false;
		} finally {
			busy = false;
		}
	}

	async function add(e: SubmitEvent) {
		e.preventDefault();
		const g = groups.list.find((x) => x.id === groupId);
		if (g && (await put(g.id, access, g.name))) {
			adding = false;
			groupId = '';
			access = 'read';
		}
	}

	async function remove(s: Share) {
		busy = true;
		error = '';
		try {
			await api(`${path}/${s.group_id}`, { method: 'DELETE' });
			onchange(shares.filter((x) => x.group_id !== s.group_id));
			ui.announce = `No longer shared with ${s.group_name}`;
		} catch (e) {
			error = e instanceof Error ? e.message : 'It is still shared';
		} finally {
			busy = false;
		}
	}
</script>

<div class="shares">
	{#if shares.length}
		<ul aria-label="Shared with">
			{#each shares as s (s.group_id)}
				<li>
					<span class="name">{s.group_name}</span>
					{#if canShare}
						<select
							class="select"
							aria-label="What {s.group_name} may do"
							value={s.access}
							disabled={busy}
							onchange={(e) => put(s.group_id, e.currentTarget.value as 'read' | 'work', s.group_name)}
						>
							<option value="read">{accessLabel.read}</option>
							<option value="work">{accessLabel.work}</option>
						</select>
						<button type="button" class="x" aria-label="Stop sharing with {s.group_name}" disabled={busy} onclick={() => remove(s)}>×</button>
					{:else}
						<span class="access">{accessLabel[s.access]}</span>
					{/if}
				</li>
			{/each}
		</ul>
	{:else}
		<p class="none">Nobody else</p>
	{/if}
	{#if canShare}
		{#if adding}
			<form onsubmit={add} aria-label="Share with a group">
				<select class="select" bind:value={groupId} aria-label="Group" required>
					<option value="" disabled>Choose a group…</option>
					{#each unshared as g (g.id)}<option value={g.id}>{g.name}</option>{/each}
				</select>
				<select class="select" bind:value={access} aria-label="What they may do">
					<option value="read">{accessLabel.read}</option>
					<option value="work">{accessLabel.work}</option>
				</select>
				<div class="row">
					<button class="btn primary" disabled={busy || !groupId}>Share</button>
					<button type="button" class="btn" onclick={() => (adding = false)}>Cancel</button>
				</div>
				<p class="hint">Its members get this record only: to read and comment, or to work on it as an agent would.</p>
			</form>
		{:else}
			<button type="button" class="btn quiet-btn" onclick={() => (adding = true)}>Share with a group</button>
		{/if}
	{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
</div>

<style>
	.shares {
		display: grid;
		gap: 0.4rem;
		min-width: 0;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.35rem;
	}
	li {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 0.2rem 0.3rem;
	}
	.name {
		grid-column: 1 / -1;
		font-weight: 550;
		overflow-wrap: anywhere;
	}
	.access,
	.none,
	.hint {
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	li .select {
		width: 100%;
		min-height: 1.9rem;
		padding: 0.15rem 0.4rem;
		font-size: 0.8125rem;
	}
	.x {
		border: 0;
		background: none;
		color: var(--ink-2);
		cursor: pointer;
		font-size: 1.1rem;
		line-height: 1;
		padding: 0 0.25rem;
	}
	.x:hover {
		color: var(--red);
	}
	form {
		display: grid;
		gap: 0.4rem;
		min-width: 0;
	}
	form .select {
		width: 100%;
		min-width: 0;
		box-sizing: border-box;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}
	.hint {
		margin: 0;
	}
	.error {
		color: var(--red);
		font-size: 0.8125rem;
	}
	.quiet-btn {
		justify-self: start;
		min-height: 2rem;
		font-weight: 500;
	}
</style>
