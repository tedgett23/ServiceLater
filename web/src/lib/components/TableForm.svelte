<script lang="ts" module>
	import type { DefField } from '$lib/catalogEditor';

	/** An app table as the definition editor sends it (tables/<name>.yaml). */
	export interface TableDefinition {
		name: string;
		label: string;
		plural: string;
		description?: string;
		display: string;
		fields: DefField[];
	}
	export const blankTable = (name: string): TableDefinition => ({
		name,
		label: '',
		plural: '',
		display: 'name',
		fields: [{ name: 'name', type: 'text', label: 'Name', required: true }]
	});
</script>

<script lang="ts">
	import FieldList from '$lib/components/FieldList.svelte';
	import FormSection from '$lib/components/FormSection.svelte';

	/**
	 * An app's table: what its rows are called, the field that names each row (text, required, unique), and its
	 * fields, in the form field syntax with no conditions (a row is not a record).
	 */
	let { value, readonly }: { value: TableDefinition; readonly: boolean } = $props();
	const textFields = $derived(value.fields.filter((f) => f.type === 'text'));
</script>

<div class="form">
	<FormSection title="Table">
		<div class="row">
			<label class="field">
				<span>Label</span>
				<input class="input" bind:value={value.label} {readonly} maxlength="60" placeholder="Company" />
			</label>
			<label class="field">
				<span>Plural</span>
				<input class="input" bind:value={value.plural} {readonly} maxlength="60" placeholder={value.label ? `${value.label}s` : 'Companies'} />
			</label>
			<label class="field">
				<span>Named by</span>
				<select class="input" bind:value={value.display} disabled={readonly} aria-describedby="display-hint">
					{#if value.display && !textFields.some((f) => f.name === value.display)}<option value={value.display}>{value.display}</option>{/if}
					{#each textFields as f (f.name)}<option value={f.name}>{f.label || f.name}</option>{/each}
				</select>
			</label>
		</div>
		<p class="hint" id="display-hint">The text field that names each row: required, and unique in the table. Imports match rows by it.</p>
		<label class="field">
			<span>Description</span>
			<textarea class="input" rows="2" bind:value={() => value.description ?? '', (v) => (value.description = v || undefined)} {readonly}></textarea>
		</label>
	</FormSection>

	<FormSection title="Fields" hint="What each row holds.">
		<FieldList bind:fields={value.fields} {readonly} conditions={false} mask={false} history />
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.row {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0.75rem;
	}
	textarea {
		resize: vertical;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
	@media (max-width: 40rem) {
		.row {
			grid-template-columns: 1fr;
		}
	}
</style>
