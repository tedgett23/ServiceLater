<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>Notifications – ServiceLater</title></svelte:head>

<DefinitionList
	kind="notification"
	title="Notifications"
	noun="notification template"
	canCreate={can(data.user, P.rulesEdit)}
	href={(app, name) => `/admin/notifications/${app}/${name}`}
>
	{#snippet intro()}
		What people are told: each template's title, body and channels. Who is told, and when, is a rule's notify action
		(<a href="/rules">Rules</a>). A change made here is kept with its app and can be undone.
	{/snippet}
</DefinitionList>
