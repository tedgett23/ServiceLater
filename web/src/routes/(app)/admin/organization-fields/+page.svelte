<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>Organization fields – ServiceLater</title></svelte:head>

<DefinitionList
	kind="organization_fields"
	title="Organization fields"
	noun="set of organization fields"
	canCreate={can(data.user, P.appsManage)}
	href={(app, name) => `/admin/organization-fields/${app}/${name}`}
	nameHint="Lowercase letters, digits and underscores: the file's name in the app."
>
	{#snippet intro()}
		Fields apps add to organizations, such as a customer’s managers group: set on each organization’s page under
		<a href="/admin/organizations">Organizations</a>, and read by scripts.
	{/snippet}
</DefinitionList>
