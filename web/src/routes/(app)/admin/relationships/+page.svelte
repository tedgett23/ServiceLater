<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>Relationship types – ServiceLater</title></svelte:head>

<DefinitionList
	kind="relationship"
	title="Relationship types"
	noun="relationship type"
	canCreate={can(data.user, P.cmdbManage)}
	href={(app, name) => `/admin/relationships/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores."
>
	{#snippet intro()}
		How configuration items can relate, read both ways, and whether trouble spreads along them (impact).
	{/snippet}
</DefinitionList>
