<script lang="ts">
	import type { RuleValue } from '$lib/rules';

	/**
	 * A rule's value: something fixed (text, a number, yes or no, one of a field's values) or an expression worked out
	 * when the rule runs (CEL, written =expr in YAML).
	 */
	let {
		value = $bindable(),
		label,
		kind = 'text',
		options = [],
		readonly = false
	}: {
		value: RuleValue | undefined;
		label: string;
		/** What a fixed value is: one line, several, a whole number, yes/no, or one of options. */
		kind?: 'text' | 'textarea' | 'number' | 'boolean' | 'choice';
		options?: { value: string; label: string }[];
		readonly?: boolean;
	} = $props();

	const isExpr = $derived(value?.expr !== undefined && value.expr !== null);
	const empty = (): RuleValue =>
		kind === 'number' ? { literal: 0 } : kind === 'boolean' ? { literal: false } : { literal: kind === 'choice' ? (options[0]?.value ?? '') : '' };

	function mode(expr: boolean) {
		if (expr === isExpr) return;
		if (expr) value = { expr: value?.literal !== undefined && kind !== 'text' && kind !== 'textarea' ? JSON.stringify(value.literal) : '' };
		else value = empty();
	}
	const lit = $derived(value?.literal);
</script>

<div class="value" role="group" aria-label={label}>
	<div class="head">
		<span class="label">{label}</span>
		<div class="segmented" role="group" aria-label="{label}: how">
			<button type="button" aria-pressed={!isExpr} disabled={readonly} onclick={() => mode(false)}>Fixed</button>
			<button type="button" aria-pressed={isExpr} disabled={readonly} onclick={() => mode(true)}>Expression</button>
		</div>
	</div>
	{#if isExpr}
		<input
			class="input mono"
			aria-label="{label} expression"
			value={value?.expr ?? ''}
			{readonly}
			spellcheck="false"
			placeholder={'record.title + " (escalated)"'}
			oninput={(e) => (value = { expr: e.currentTarget.value })}
		/>
	{:else if kind === 'textarea'}
		<textarea class="input" aria-label={label} rows="3" value={String(lit ?? '')} {readonly} oninput={(e) => (value = { literal: e.currentTarget.value })}></textarea>
	{:else if kind === 'number'}
		<input class="input num" type="number" step="1" aria-label={label} value={Number(lit ?? 0)} {readonly} oninput={(e) => (value = { literal: Math.trunc(Number(e.currentTarget.value)) })} />
	{:else if kind === 'boolean'}
		<select class="input" aria-label={label} value={String(lit === true)} disabled={readonly} onchange={(e) => (value = { literal: e.currentTarget.value === 'true' })}>
			<option value="true">Yes</option>
			<option value="false">No</option>
		</select>
	{:else if kind === 'choice'}
		<select class="input" aria-label={label} value={String(lit ?? '')} disabled={readonly} onchange={(e) => (value = { literal: e.currentTarget.value })}>
			{#each options as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
		</select>
	{:else}
		<input class="input" aria-label={label} value={String(lit ?? '')} {readonly} oninput={(e) => (value = { literal: e.currentTarget.value })} />
	{/if}
</div>

<style>
	.value {
		display: grid;
		gap: 0.35rem;
		min-width: 0;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.label {
		font-size: 0.875rem;
		font-weight: 600;
		flex: 1;
	}
	.segmented {
		font-size: 0.75rem;
	}
	.input {
		width: 100%;
		min-height: 2.1rem;
		padding: 0.35rem 0.55rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
		color: var(--ink);
		font: inherit;
	}
	.num {
		width: 8rem;
	}
	.mono {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
	}
	textarea.input {
		resize: vertical;
	}
</style>
