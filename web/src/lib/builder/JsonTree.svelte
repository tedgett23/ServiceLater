<script lang="ts">
	import JsonTree from './JsonTree.svelte';
	import { ui } from '$lib/ui.svelte';

	/**
	 * A value as an expandable tree: objects and lists open a level at a time, long lists show their first items. A
	 * value the server trimmed ({"$trimmed": {...}, "$value": part}) says how large it was. Each key is the path an
	 * expression reads it by (vars.fetch_body.result): drag it into a field, or click to copy it.
	 */
	let { value, path = '', open = 1, label }: { value: unknown; path?: string; open?: number; label?: string } = $props();

	const SHOW = 50;
	type Trim = { bytes?: number; items?: number; chars?: number };
	const trimmed = $derived(value && typeof value === 'object' && !Array.isArray(value) && '$trimmed' in (value as object) ? (value as { $trimmed: Trim; $value?: unknown }) : null);
	const inner = $derived(trimmed ? trimmed.$value : value);
	const isObj = $derived(inner !== null && typeof inner === 'object');
	const entries = $derived.by((): [string, unknown][] => {
		if (!isObj) return [];
		return Array.isArray(inner) ? inner.map((v, i) => [String(i), v]) : Object.entries(inner as Record<string, unknown>).sort(([a], [b]) => a.localeCompare(b));
	});
	// svelte-ignore state_referenced_locally
	let expanded = $state(open > 0);
	let all = $state(false);

	const childPath = (k: string) => (Array.isArray(inner) ? `${path}[${k}]` : /^[a-z_][a-z0-9_]*$/i.test(k) ? (path ? `${path}.${k}` : k) : `${path}["${k}"]`);
	const size = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} bytes`);
	function preview(v: unknown): string {
		if (v === null) return 'null';
		if (typeof v === 'string') return JSON.stringify(v.length > 120 ? v.slice(0, 120) + '…' : v);
		if (Array.isArray(v)) return `${v.length} ${v.length === 1 ? 'item' : 'items'}`;
		if (typeof v === 'object') {
			if ('$trimmed' in (v as object)) {
				const t = (v as { $trimmed: Trim }).$trimmed;
				return t.items !== undefined ? `${t.items} items, ${size(t.bytes ?? 0)}` : t.chars !== undefined ? `${t.chars} characters` : size(t.bytes ?? 0);
			}
			const n = Object.keys(v).length;
			return `{${n} ${n === 1 ? 'key' : 'keys'}}`;
		}
		return String(v);
	}
	const kind = (v: unknown) => (v === null ? 'null' : typeof v === 'string' ? 'str' : typeof v === 'number' || typeof v === 'boolean' ? 'num' : 'obj');
	async function copy(p: string) {
		try {
			await navigator.clipboard.writeText(p);
			ui.announce = `Copied ${p}`;
		} catch {
			/* clipboard refused (plain http): dragging still works */
		}
	}
</script>

{#if label !== undefined}
	<div class="row">
		{#if isObj}
			<button type="button" class="tw" aria-expanded={expanded} aria-label="{expanded ? 'Collapse' : 'Expand'} {label}" onclick={() => (expanded = !expanded)}>{expanded ? '▾' : '▸'}</button>
		{:else}<span class="tw"></span>{/if}
		<button
			type="button"
			class="key"
			draggable="true"
			title="Drag into a field, or click to copy {path}"
			ondragstart={(e) => e.dataTransfer?.setData('text/plain', path)}
			onclick={() => copy(path)}>{label}</button
		>
		{#if !isObj || !expanded}<span class="val {kind(inner)}">{preview(trimmed ?? inner)}</span>{/if}
		{#if trimmed && expanded}<span class="note">trimmed: {preview(trimmed)}, first part shown</span>{/if}
	</div>
{/if}
{#if isObj && (expanded || label === undefined)}
	<ul class:nested={label !== undefined}>
		{#each all ? entries : entries.slice(0, SHOW) as [k, v] (k)}
			<li><JsonTree value={v} path={childPath(k)} label={k} open={open - 1} /></li>
		{/each}
		{#if entries.length > SHOW && !all}
			<li><button type="button" class="more" onclick={() => (all = true)}>Show {entries.length - SHOW} more</button></li>
		{/if}
		{#if !entries.length}<li class="empty">{Array.isArray(inner) ? 'no items' : 'nothing'}</li>{/if}
	</ul>
{/if}

<style>
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		font: 0.78rem/1.75 var(--font-mono);
	}
	ul.nested {
		padding-left: 1rem;
	}
	.row {
		display: flex;
		align-items: baseline;
		gap: 0.35rem;
		min-width: 0;
		font: 0.78rem/1.75 var(--font-mono);
	}
	.tw {
		flex: none;
		width: 0.9rem;
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink-2);
		cursor: pointer;
		font: inherit;
	}
	.key {
		flex: none;
		padding: 0 0.3rem;
		border: 0;
		border-radius: 4px;
		background: var(--blue-soft);
		color: var(--blue);
		font: inherit;
		cursor: grab;
	}
	.val {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		color: var(--ink-2);
	}
	.val.str {
		color: var(--green);
	}
	.val.num {
		color: var(--kind-http);
	}
	.note {
		font-family: var(--font-body);
		font-size: 0.72rem;
		color: var(--ink-2);
	}
	.more {
		border: 0;
		background: none;
		color: var(--blue);
		font: inherit;
		cursor: pointer;
		padding: 0 0 0 1.25rem;
	}
	.empty {
		color: var(--ink-2);
		padding-left: 1.25rem;
	}
</style>
