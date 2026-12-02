<script lang="ts">
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
</script>

<svelte:head><title>SLAs – ServiceLater</title></svelte:head>

<DefinitionList
	kind="sla"
	title="SLAs"
	noun="SLA"
	canCreate={can(data.user, P.slasManage)}
	href={(app, name) => `/admin/slas/${app}/${name}`}
	nameHint="Lowercase letters, digits and dashes."
>
	{#snippet intro()}
		Clocks on records: when they start, pause and stop, how long a record has, in which hours, and what happens as the
		time runs out. Hours come from <a href="/admin/calendars">Calendars</a>; a group's own hours are set on its page under
		<a href="/admin/groups">Groups</a>. Running clocks keep the SLA they started with until their record next changes.
	{/snippet}
</DefinitionList>
