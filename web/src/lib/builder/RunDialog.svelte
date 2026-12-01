<script lang="ts">
	import { api } from '$lib/api';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import type { WorkflowRun } from '$lib/types';

	/**
	 * Starting a workflow by hand (POST /workflow-runs, workflows:run): on a record of its type, or on none, as its
	 * schedule or webhook would; with variables to begin with, as JSON. It starts the saved version.
	 */
	let {
		app,
		name,
		recordType,
		webhook = false,
		dirty = false,
		onstarted,
		onclose
	}: { app: string; name: string; recordType: string; webhook?: boolean; dirty?: boolean; onstarted: (r: WorkflowRun) => void; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let record = $state('');
	let vars = $state('{}');
	let error = $state('');
	let starting = $state(false);
	$effect(() => {
		if (dialog && !dialog.open) dialog.showModal();
	});
	const parsed = $derived.by((): { ok: true; value: Record<string, unknown> } | { ok: false; why: string } => {
		const text = vars.trim();
		if (!text) return { ok: true, value: {} };
		try {
			const v = JSON.parse(text);
			if (v === null || typeof v !== 'object' || Array.isArray(v)) return { ok: false, why: 'Variables are a JSON object: {"name": value}.' };
			return { ok: true, value: v };
		} catch (e) {
			return { ok: false, why: `Not JSON: ${e instanceof Error ? e.message : e}` };
		}
	});
	async function start(e: SubmitEvent) {
		e.preventDefault();
		if (!parsed.ok) return;
		starting = true;
		error = '';
		try {
			const body: Record<string, unknown> = { workflow: `${app}/${name}`, vars: parsed.value };
			if (record.trim()) body.ticket = record.trim();
			onstarted(await api<WorkflowRun>('/api/v1/workflow-runs', { method: 'POST', body }));
		} catch (err) {
			error = err instanceof Error ? err.message : 'It did not start';
		} finally {
			starting = false;
		}
	}
</script>

<dialog bind:this={dialog} aria-labelledby="run-h" onclose={onclose}>
	<form onsubmit={start}>
		<h2 id="run-h">Run {name}</h2>
		{#if dirty}<p class="warn">It runs the saved version: save your changes first to run them.</p>{/if}
		<div class="field">
			<label for="run-record">{lifecycle.typeLabel(recordType)} record <span class="opt">(optional)</span></label>
			<input id="run-record" bind:value={record} placeholder="A reference, such as INC42" autocomplete="off" />
			<small class="hint">Leave it empty to run without one, as its schedule{webhook ? ' or webhook' : ''} would.</small>
		</div>
		<div class="field">
			<label for="run-vars">Variables</label>
			<textarea id="run-vars" bind:value={vars} rows="6" spellcheck="false"></textarea>
			<small class="hint">
				A JSON object; each is vars.&lt;name&gt; in its steps.{webhook ? ' What a webhook sends is vars.payload.' : ''}
			</small>
			{#if !parsed.ok}<small class="bad">{parsed.why}</small>{/if}
		</div>
		{#if error}<p class="bad" role="alert">{error}</p>{/if}
		<div class="row">
			<button type="submit" class="btn primary" disabled={starting || !parsed.ok}>{starting ? 'Starting…' : 'Run'}</button>
			<button type="button" class="btn" onclick={() => dialog?.close()}>Cancel</button>
		</div>
	</form>
</dialog>

<style>
	dialog {
		width: min(32rem, calc(100vw - 2rem));
		padding: 0;
		border: 1px solid var(--rule);
		border-radius: 12px;
		background: var(--raised);
		color: var(--ink);
		box-shadow: var(--shadow-pop);
	}
	dialog::backdrop {
		background: color-mix(in srgb, var(--ink) 35%, transparent);
	}
	form {
		display: grid;
		gap: 0.9rem;
		padding: 1.1rem 1.2rem;
	}
	h2 {
		font: 650 1.05rem/1.3 var(--font-display);
	}
	textarea {
		font-family: var(--font-mono);
		font-size: 0.85rem;
	}
	.opt,
	.hint {
		color: var(--ink-2);
		font-weight: 400;
	}
	.warn {
		padding: 0.45rem 0.6rem;
		background: var(--marker-soft);
		border-radius: var(--radius);
		font-size: 0.85rem;
	}
	.bad {
		color: var(--red);
		font-size: 0.85rem;
	}
	.row {
		display: flex;
		gap: 0.5rem;
	}
</style>
