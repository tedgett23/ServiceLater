<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>Record types – ServiceLater</title></svelte:head>

<DefinitionList
	kind="record_type"
	title="Record types"
	noun="record type"
	canCreate={can(data.user, P.appsManage)}
	href={(app, name) => `/admin/record-types/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores: what rules and the API call it."
>
	{#snippet intro()}
		Kinds of record apps add, each with its own prefix and numbering. A type is in use once its app also gives it a
		lifecycle (<a href="/admin/lifecycles">Lifecycles</a>); its fields are its form (<a href="/admin/forms">Forms</a>).
	{/snippet}
</DefinitionList>
