<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import PersonFieldsForm, { blankPersonFields, type PersonFieldsDef } from '$lib/components/PersonFieldsForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
</script>

<svelte:head><title>{name} – People fields – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="person_fields"
		{app}
		{name}
		noun="set of people fields"
		list={{ href: '/admin/person-fields', label: 'People fields' }}
		title={(v: PersonFieldsDef) => v.section || name}
		canEdit={can(data.user, P.appsManage)}
		permission="apps:manage"
		blank={() => blankPersonFields(name, app)}
	>
		{#snippet form({ value, readonly }: { value: PersonFieldsDef; readonly: boolean; options: unknown })}
			<PersonFieldsForm {value} {readonly} {app} />
		{/snippet}
	</DefinitionEditor>
{/key}
