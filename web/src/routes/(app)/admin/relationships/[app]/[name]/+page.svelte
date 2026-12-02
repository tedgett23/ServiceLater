<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import RelationshipForm, { blankRelationship, type RelationshipDef } from '$lib/components/RelationshipForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
</script>

<svelte:head><title>{name} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="relationship"
		{app}
		{name}
		noun="relationship type"
		list={{ href: '/admin/relationships', label: 'Relationship types' }}
		title={(v) => v.label || name}
		canEdit={can(data.user, P.cmdbManage)}
		permission="cmdb:manage"
		blank={() => blankRelationship(name)}
	>
		{#snippet form({ value, readonly, options }: { value: RelationshipDef; readonly: boolean; options: unknown })}
			<RelationshipForm {value} {readonly} />
		{/snippet}
	</DefinitionEditor>
{/key}
