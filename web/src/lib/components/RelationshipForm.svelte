<script lang="ts" module>
	/** A CMDB relationship type as the definition editor sends it (relationships/<name>.yaml). */
	export interface RelationshipDef {
		name: string;
		label: string;
		reverse: string;
		impact?: boolean;
	}
	export const blankRelationship = (name: string): RelationshipDef => ({ name, label: '', reverse: '' });
</script>

<script lang="ts">
	import FormSection from '$lib/components/FormSection.svelte';

	/** How two configuration items can relate, read both ways, and whether trouble spreads along it. */
	let { value, readonly }: { value: RelationshipDef; readonly: boolean } = $props();
</script>

<div class="form">
	<FormSection title="Reading it" hint="From the first item to the second, and back.">
		<div class="row">
			<label class="field">
				<span>Forwards</span>
				<input class="input" bind:value={value.label} {readonly} maxlength="60" placeholder="depends on" />
			</label>
			<label class="field">
				<span>Backwards</span>
				<input class="input" bind:value={value.reverse} {readonly} maxlength="60" placeholder="is used by" />
			</label>
		</div>
		<p class="example">
			Payroll <strong>{value.label || 'depends on'}</strong> postgres-01 · postgres-01 <strong>{value.reverse || 'is used by'}</strong> Payroll
		</p>
	</FormSection>

	<FormSection title="Impact">
		<label class="check">
			<input type="checkbox" bind:checked={() => !!value.impact, (v) => (value.impact = v || undefined)} disabled={readonly} />
			Trouble with the second item affects the first (an outage of postgres-01 affects Payroll)
		</label>
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.example {
		margin: 0;
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius);
		background: var(--surface);
		border: 1px solid var(--rule);
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	.example strong {
		color: var(--ink);
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.9rem;
	}
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
		}
	}
</style>
