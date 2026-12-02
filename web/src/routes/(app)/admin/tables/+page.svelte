<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>Tables – ServiceLater</title></svelte:head>

<DefinitionList
	kind="table"
	title="Tables"
	noun="table"
	canCreate={can(data.user, P.appsManage)}
	href={(app, name) => `/admin/tables/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores: what rules, scripts and the API call it."
>
	{#snippet intro()}
		Reference data apps add, such as companies: each table's fields and the field that names its rows. Their rows are under
		<a href="/data">Data</a>; who may read and change them is the data:read and data:write permissions in roles.
	{/snippet}
</DefinitionList>
