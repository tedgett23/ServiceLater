<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '$lib/api';
	import DefinitionList from '$lib/components/DefinitionList.svelte';
	import { can, P, type RecordType } from '$lib/types';

	let { data } = $props();
	// A set of added fields is named by the record type it adds them to; any app may add to any type but its own.
	let types = $state<RecordType[]>([]);
	onMount(async () => {
		types = (await api<{ items: RecordType[] }>('/api/v1/record-types').catch(() => ({ items: [] }))).items;
	});
	const typeLabel = (t: string) => types.find((x) => x.type === t)?.label ?? t;
</script>

<svelte:head><title>Added fields – ServiceLater</title></svelte:head>

<DefinitionList
	kind="fields"
	title="Added fields"
	noun="set of added fields"
	canCreate={can(data.user, P.formsManage)}
	href={(app, name) => `/admin/added-fields/${app}/${name}`}
	names={() => types.map((t) => ({ value: t.type, label: t.label }))}
	labelOf={(d) => `${typeLabel(d.name)}: ${d.label}`}
>
	{#snippet intro()}
		Fields an app adds to a record type another app owns (an import's source number on incidents, say): their own section
		on every form of the type, never required. The type's own fields are its form (<a href="/admin/forms">Forms</a>).
	{/snippet}
</DefinitionList>
