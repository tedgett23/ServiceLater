<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import ClassForm, { blankClass, type ClassDef } from '$lib/components/ClassForm.svelte';
	import { can, P } from '$lib/types';
	import { onMount } from 'svelte';
	import { listDefinitions, type DefinitionSummary } from '$lib/definitions';
	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');

	// A class extends another class of the same app.
	let classes = $state<DefinitionSummary[]>([]);
	onMount(async () => {
		classes = (await listDefinitions('class').catch(() => ({ items: [] }))).items;
	});
	const parents = $derived(classes.filter((c) => c.app === app && c.name !== name).map((c) => ({ name: c.name, label: c.label })));
</script>

<svelte:head><title>{name} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="class"
		{app}
		{name}
		noun="class"
		list={{ href: '/admin/classes', label: 'CMDB classes' }}
		title={(v) => v.label || name}
		canEdit={can(data.user, P.cmdbManage)}
		permission="cmdb:manage"
		blank={() => blankClass(name)}
	>
		{#snippet form({ value, readonly, options }: { value: ClassDef; readonly: boolean; options: unknown })}
			<ClassForm {value} {readonly} {parents} />
		{/snippet}
	</DefinitionEditor>
{/key}
