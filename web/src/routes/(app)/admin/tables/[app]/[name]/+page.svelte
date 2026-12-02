<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import TableForm, { blankTable, type TableDefinition } from '$lib/components/TableForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
</script>

<svelte:head><title>{name} – Tables – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="table"
		{app}
		{name}
		noun="table"
		list={{ href: '/admin/tables', label: 'Tables' }}
		title={(v: TableDefinition) => v.plural || name}
		canEdit={can(data.user, P.appsManage)}
		permission="apps:manage"
		blank={() => blankTable(name)}
	>
		{#snippet form({ value, readonly }: { value: TableDefinition; readonly: boolean; options: unknown })}
			<TableForm {value} {readonly} />
		{/snippet}
	</DefinitionEditor>
{/key}
