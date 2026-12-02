<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>CMDB classes – ServiceLater</title></svelte:head>

<DefinitionList
	kind="class"
	title="CMDB classes"
	noun="class"
	canCreate={can(data.user, P.cmdbManage)}
	href={(app, name) => `/admin/classes/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores."
>
	{#snippet intro()}
		What a configuration item can be, and the fields each kind has. A class may extend another of its app.
	{/snippet}
</DefinitionList>
