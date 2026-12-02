<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import FieldSetForm, { blankFieldSet, type FieldSetDef } from '$lib/components/FieldSetForm.svelte';
	import { can, P } from '$lib/types';
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import { recordConditionFields } from '$lib/conditionFields';
	import { forms } from '$lib/forms.svelte';
	import { lifecycle } from '$lib/lifecycle.svelte';
	import type { Group } from '$lib/types';
	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');

	// Added fields are named by the record type they are added to; their conditions test its fields.
	let groups = $state<Group[]>([]);
	onMount(async () => {
		groups = (await api<{ items: Group[] }>('/api/v1/groups').catch(() => ({ items: [] }))).items;
		await lifecycle.ensure();
		await forms.ensure(name).catch(() => {});
	});
	const condFields = $derived(recordConditionFields(name, groups));
</script>

<svelte:head><title>Added fields – {lifecycle.typeLabel(name)} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="fields"
		{app}
		{name}
		noun="set of added fields"
		list={{ href: '/admin/added-fields', label: 'Added fields' }}
		title={() => `${app}'s fields on ${lifecycle.typeLabel(name).toLowerCase()} records`}
		canEdit={can(data.user, P.formsManage)}
		permission="forms:manage"
		blank={() => blankFieldSet(name, app)}
	>
		{#snippet form({ value, readonly, options }: { value: FieldSetDef; readonly: boolean; options: unknown })}
			<FieldSetForm {value} {readonly} {app} {condFields} />
		{/snippet}
	</DefinitionEditor>
{/key}
