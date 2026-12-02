<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P, type RecordType } from '$lib/types';

	let { data } = $props();
	// A new lifecycle is for a record type that has none yet.
	let types = $state<RecordType[]>([]);
	onMount(async () => {
		types = (await api<{ items: RecordType[] }>('/api/v1/record-types').catch(() => ({ items: [] }))).items;
	});
</script>

<svelte:head><title>Lifecycles – ServiceLater</title></svelte:head>

<DefinitionList
	kind="lifecycle"
	title="Lifecycles"
	noun="lifecycle"
	canCreate={can(data.user, P.workflowsEdit)}
	href={(app, name) => `/admin/lifecycles/${app}/${name}`}
	names={(taken) => types.filter((t) => !taken.has(t.type)).map((t) => ({ value: t.type, label: t.label }))}
	labelOf={(d) => types.find((t) => t.type === d.name)?.label ?? d.name}
>
	{#snippet intro()}
		Each record type's statuses and the moves between them. Apps ship them; a change made here is kept with its app,
		apart from what the app ships, and can be undone.
	{/snippet}
</DefinitionList>
