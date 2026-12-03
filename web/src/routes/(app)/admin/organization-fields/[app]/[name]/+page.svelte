<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import PersonFieldsForm, { type PersonFieldsDef } from '$lib/components/PersonFieldsForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
	const blank = (): PersonFieldsDef => ({
		name,
		section: '',
		fields: [{ name: `${app.replaceAll('-', '_')}_account`, type: 'text', label: 'Account' }]
	});
</script>

<svelte:head><title>{name} – Organization fields – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="organization_fields"
		{app}
		{name}
		noun="set of organization fields"
		list={{ href: '/admin/organization-fields', label: 'Organization fields' }}
		title={(v: PersonFieldsDef) => v.section || name}
		canEdit={can(data.user, P.appsManage)}
		permission="apps:manage"
		{blank}
	>
		{#snippet form({ value, readonly }: { value: PersonFieldsDef; readonly: boolean; options: unknown })}
			<PersonFieldsForm {value} {readonly} {app} of="organizations" />
		{/snippet}
	</DefinitionEditor>
{/key}
