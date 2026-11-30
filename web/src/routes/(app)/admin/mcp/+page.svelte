<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { copyText } from '$lib/clipboard';
	import { ui } from '$lib/ui.svelte';

	type Settings = { enabled: boolean; read_only: boolean; public_comments: boolean };
	type Tool = { name: string; title: string; description: string; read_only: boolean; permissions: string[] };
	type Response = Settings & { path: string; tools: Tool[] };

	let saved = $state<Settings | null>(null);
	let form = $state<Settings | null>(null);
	let tools = $state<Tool[]>([]);
	let path = $state('/mcp');
	let saving = $state(false);
	let error = $state('');
	let copied = $state(false);

	function take(r: Response) {
		const { path: p, tools: t, ...s } = r;
		saved = s;
		form = { ...s };
		tools = t;
		path = p;
	}

	onMount(async () => {
		try {
			take(await api<Response>('/api/v1/settings/mcp'));
		} catch (e) {
			error = e instanceof Error ? e.message : 'Could not load the MCP settings';
		}
	});

	const dirty = $derived(
		!!form && !!saved && (form.enabled !== saved.enabled || form.read_only !== saved.read_only || form.public_comments !== saved.public_comments)
	);
	const endpoint = $derived(typeof location === 'undefined' ? path : location.origin + path);
	const command = $derived(`claude mcp add --transport http servicelater ${endpoint} --header "Authorization: Bearer slk_…"`);
	const reads = $derived(tools.filter((t) => t.read_only));
	const changes = $derived(tools.filter((t) => !t.read_only));

	async function save(e: Event) {
		e.preventDefault();
		if (!form) return;
		saving = true;
		error = '';
		try {
			take(await api<Response>('/api/v1/settings/mcp', { method: 'PUT', body: form }));
			ui.announce = 'MCP settings saved';
		} catch (err) {
			error = err instanceof Error ? err.message : 'The MCP settings didn’t save';
		} finally {
			saving = false;
		}
	}

	async function copy() {
		if (await copyText(command)) {
			copied = true;
			setTimeout(() => (copied = false), 2000);
		} else {
			copied = false;
			ui.announce = 'Could not copy: select the text and copy it yourself';
		}
	}
</script>

<svelte:head><title>MCP – ServiceLater</title></svelte:head>

<div class="page">
	<h1>MCP</h1>
	<p class="lede">
		Let AI agents work with ServiceLater over the Model Context Protocol: find and work records, search knowledge, and build workflows, rules and
		scripts. An agent does only what its API key may do, checked by the same rules as everyone else.
	</p>

	{#if error}<p class="error" role="alert">{error}</p>{/if}

	{#if form}
		<form onsubmit={save}>
			<fieldset>
				<legend>Server</legend>
				<label class="check">
					<input type="checkbox" bind:checked={form.enabled} />
					<span><strong>Let agents connect</strong><small class="hint">Off, <code>{path}</code> answers as if it were not there.</small></span>
				</label>
				<label class="check">
					<input type="checkbox" bind:checked={form.read_only} disabled={!form.enabled} />
					<span><strong>Read only</strong><small class="hint">Agents may look but change nothing: only the tools that read are offered.</small></span>
				</label>
				<label class="check">
					<input type="checkbox" bind:checked={form.public_comments} disabled={!form.enabled || form.read_only} />
					<span>
						<strong>Agents may write to requesters</strong>
						<small class="hint">
							Off, an agent’s comments are internal notes. On, it may post comments the requester sees and is emailed about: text an agent read
							in a ticket could then be sent out.
						</small>
					</span>
				</label>
			</fieldset>

			<fieldset>
				<legend>Connecting an agent</legend>
				<p class="hint">
					Agents sign in with a service account’s API key, never a password. Add a service account under <a href="/admin/users">Users</a>,
					give it the roles the agent needs (an agent that triages needs no workflow editing), and make it a key, narrowed if you like.
				</p>
				<div class="endpoint">
					<span class="label">Address</span>
					<code class="mono">{endpoint}</code>
				</div>
				<div class="command">
					<pre class="mono" aria-label="Command for Claude Code">{command}</pre>
					<button type="button" class="btn" onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
				</div>
				<p class="hint">Any client that speaks Streamable HTTP and can send a header connects the same way.</p>
			</fieldset>

			<div class="actions">
				<button class="btn primary" disabled={!dirty || saving}>{saving ? 'Saving…' : 'Save'}</button>
			</div>
		</form>

		<section aria-labelledby="tools-h">
			<h2 id="tools-h">Tools</h2>
			<p class="hint">An agent is offered the tools its key’s permissions allow. Each one is a request to the API, and the API decides.</p>
			{#each [{ id: 'reads', title: 'Reading', list: reads }, { id: 'changes', title: 'Changing', list: changes }] as group (group.id)}
				<h3 id="tools-{group.id}">{group.title}</h3>
				<table aria-labelledby="tools-{group.id}">
					<thead><tr><th scope="col">Tool</th><th scope="col">What it does</th><th scope="col">Needs</th></tr></thead>
					<tbody>
						{#each group.list as t (t.name)}
							<tr>
								<td><code class="mono">{t.name}</code></td>
								<td>{t.description}</td>
								<td class="needs">{#if t.permissions.length}{t.permissions.join(' or ')}{:else}<span class="hint">Any key</span>{/if}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{/each}
		</section>
	{/if}
</div>

<style>
	.page {
		height: 100%;
		overflow-y: auto;
		padding: 1rem 1.25rem 2rem;
		max-width: 60rem;
	}
	h1 {
		font: 650 1.375rem/1.3 var(--font-display);
	}
	h2 {
		margin: 1.5rem 0 0.25rem;
		font: 650 1.0625rem/1.3 var(--font-display);
	}
	h3 {
		margin: 1rem 0 0.4rem;
		font: 650 0.9375rem/1.3 var(--font-display);
		color: var(--ink-2);
	}
	.lede {
		margin: 0.25rem 0 1rem;
		color: var(--ink-2);
		max-width: 48rem;
	}
	form {
		display: grid;
		max-width: 48rem;
	}
	fieldset {
		display: grid;
		gap: 0.75rem;
		margin: 0;
		padding: 1.1rem 0;
		border: 0;
		border-top: 1px solid var(--rule);
		min-width: 0;
	}
	legend {
		float: left;
		width: 100%;
		padding: 0;
		font: 650 1.0625rem/1.3 var(--font-display);
	}
	.check {
		display: flex;
		align-items: flex-start;
		gap: 0.6rem;
	}
	.check input {
		margin-top: 0.2rem;
	}
	.check span {
		display: grid;
		gap: 0.15rem;
	}
	.check strong {
		font-weight: 600;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.85rem;
	}
	.endpoint {
		display: flex;
		align-items: baseline;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	.label {
		font-size: 0.875rem;
		font-weight: 600;
	}
	.mono {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
	}
	.command {
		display: flex;
		align-items: flex-start;
		gap: 0.5rem;
	}
	.command pre {
		flex: 1;
		min-width: 0;
		margin: 0;
		padding: 0.6rem 0.75rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		gap: 0.5rem;
		padding-top: 1rem;
		border-top: 1px solid var(--rule);
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.875rem;
	}
	th {
		text-align: left;
		font-weight: 600;
		color: var(--ink-2);
		padding: 0.4rem 0.6rem 0.4rem 0;
		border-bottom: 1px solid var(--rule);
	}
	td {
		vertical-align: top;
		padding: 0.5rem 0.6rem 0.5rem 0;
		border-bottom: 1px solid var(--rule);
	}
	td:first-child {
		white-space: nowrap;
	}
	.needs {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--ink-2);
	}
	.error {
		color: var(--red);
		font-weight: 600;
	}
	@media (max-width: 40rem) {
		table thead {
			display: none;
		}
		table tr {
			display: grid;
			padding: 0.5rem 0;
			border-bottom: 1px solid var(--rule);
		}
		td {
			border: 0;
			padding: 0.1rem 0;
		}
	}
</style>
