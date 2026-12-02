<script lang="ts" module>
	import type { DefField } from '$lib/catalogEditor';

	/** Fields an app adds to another app's record type, as the definition editor sends them (fields/<type>.yaml). */
	export interface FieldSetDef {
		record_type: string;
		section: string;
		create?: boolean;
		fields: DefField[];
	}
	export const blankFieldSet = (type: string, appLabel: string): FieldSetDef => ({ record_type: type, section: appLabel, fields: [] });
	/** What the names of an app's added fields start with: servicenow_sync_ for servicenow-sync. */
	export const fieldPrefix = (app: string) => `${app.replaceAll('-', '_')}_`;
</script>

<script lang="ts">
	import FieldList from '$lib/components/FieldList.svelte';
	import FormSection from '$lib/components/FormSection.svelte';
	import type { SimpleField } from '$lib/conditions';

	/**
	 * Fields an app adds to a record type it does not own: shown in their own section on every form of the type, never
	 * required (they would hold every save of someone else's type hostage), named after the app.
	 */
	let { value, readonly, app, condFields }: { value: FieldSetDef; readonly: boolean; app: string; condFields: SimpleField[] } = $props();
</script>

<div class="form">
	<FormSection title="Section" hint="Where they sit on the record, at the end.">
		<label class="field">
			<span>Heading</span>
			<input class="input" bind:value={value.section} {readonly} maxlength="60" />
		</label>
		<label class="check">
			<input type="checkbox" bind:checked={() => !!value.create, (v) => (value.create = v || undefined)} disabled={readonly} />
			Ask for them when a record is filed too
		</label>
	</FormSection>

	<FormSection title="Fields" hint="Names start with {fieldPrefix(app)}, so two apps' fields never meet.">
		<FieldList bind:fields={value.fields} {readonly} required={false} prefix={fieldPrefix(app)} {condFields} history />
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-size: 0.9rem;
	}
</style>
