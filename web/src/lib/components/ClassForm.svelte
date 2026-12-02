<script lang="ts" module>
	import type { DefField } from '$lib/catalogEditor';

	/** A CMDB class as the definition editor sends it (classes/<name>.yaml): its own fields, not inherited ones. */
	export interface ClassDef {
		name: string;
		label: string;
		description?: string;
		extends?: string;
		fields?: DefField[];
	}
	export const blankClass = (name: string): ClassDef => ({ name, label: '', fields: [] });
</script>

<script lang="ts">
	import FieldList from '$lib/components/FieldList.svelte';
	import FormSection from '$lib/components/FormSection.svelte';

	/**
	 * A kind of configuration item: its name, the class of the same app it extends (whose fields come first), and its own
	 * fields, in the form field syntax with no conditions (an item is not a record).
	 */
	let { value, readonly, parents }: { value: ClassDef; readonly: boolean; parents: { name: string; label: string }[] } = $props();
</script>

<div class="form">
	<FormSection title="Class">
		<div class="row">
			<label class="field">
				<span>Label</span>
				<input class="input" bind:value={value.label} {readonly} maxlength="60" placeholder="Database server" />
			</label>
			<label class="field">
				<span>Extends</span>
				<select class="input" value={value.extends ?? ''} disabled={readonly} onchange={(e) => (value.extends = e.currentTarget.value || undefined)}>
					<option value="">Nothing</option>
					{#if value.extends && !parents.some((p) => p.name === value.extends)}<option value={value.extends}>{value.extends}</option>{/if}
					{#each parents as p (p.name)}<option value={p.name}>{p.label}</option>{/each}
				</select>
			</label>
		</div>
		<p class="hint">An item of this class has the fields of the class it extends first, and is found as one of those too.</p>
		<label class="field">
			<span>Description</span>
			<textarea class="input" rows="2" bind:value={() => value.description ?? '', (v) => (value.description = v || undefined)} {readonly}></textarea>
		</label>
	</FormSection>

	<FormSection title="Fields" hint="Its own, after those it inherits.">
		<FieldList bind:fields={() => value.fields ?? [], (v) => (value.fields = v)} {readonly} conditions={false} mask={false} history />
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
