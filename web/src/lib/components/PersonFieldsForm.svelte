<script lang="ts" module>
	import type { DefField } from '$lib/catalogEditor';

	/** Fields an app adds to people as the definition editor sends them (people/<name>.yaml). */
	export interface PersonFieldsDef {
		name: string;
		section: string;
		fields: DefField[];
	}
	export const blankPersonFields = (name: string, app: string): PersonFieldsDef => ({
		name,
		section: '',
		fields: [{ name: `${app.replaceAll('-', '_')}_company`, type: 'text', label: 'Company' }]
	});
</script>

<script lang="ts">
	import FieldList from '$lib/components/FieldList.svelte';
	import FormSection from '$lib/components/FormSection.svelte';

	/**
	 * Fields an app adds to people: the heading they sit under on a person's page, and the fields. Names start with
	 * the app's name; none is required and none has conditions (a person is not a record).
	 */
	let { value, readonly, app, of = 'people' }: { value: PersonFieldsDef; readonly: boolean; app: string; of?: 'people' | 'organizations' } =
		$props();
	const orgs = $derived(of === 'organizations');
</script>

<div class="form">
	<FormSection title="Section">
		<label class="field">
			<span>Heading</span>
			<input class="input" bind:value={value.section} {readonly} maxlength="100" placeholder="Customer" aria-describedby="section-hint" />
		</label>
		<p class="hint" id="section-hint">
			{#if orgs}What the fields are shown under on an organization's page. Scripts read them as organization(id).fields.&lt;name&gt;.{:else}What the fields are shown under on a person's page. Rules read the requester's as record.requester_fields.&lt;name&gt;.{/if}
		</p>
	</FormSection>
	<FormSection title="Fields" hint={orgs ? 'What each organization may hold.' : 'What each person may hold.'}>
		<FieldList bind:fields={value.fields} {readonly} required={false} conditions={false} prefix="{app.replaceAll('-', '_')}_" history />
	</FormSection>
</div>

<style>
	.form {
		display: grid;
		gap: 1.5rem;
	}
	.hint {
		margin: 0;
		color: var(--ink-2);
		font-size: 0.8125rem;
	}
</style>
