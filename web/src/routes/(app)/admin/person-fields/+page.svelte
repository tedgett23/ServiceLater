<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>People fields – ServiceLater</title></svelte:head>

<DefinitionList
	kind="person_fields"
	title="People fields"
	noun="set of people fields"
	canCreate={can(data.user, P.appsManage)}
	href={(app, name) => `/admin/person-fields/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores: the file's name in the app."
>
	{#snippet intro()}
		Fields apps add to people, such as a customer's company: set on each person's page under
		<a href="/admin/users">Users</a>, and read by rules as the requester's.
	{/snippet}
</DefinitionList>
