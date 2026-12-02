<script lang="ts">
	import { page } from '$app/state';
	import DefinitionEditor from '$lib/components/DefinitionEditor.svelte';
	import NotificationForm, { blankNotification, type NotificationDef, type NotificationOptions } from '$lib/components/NotificationForm.svelte';
	import { can, P } from '$lib/types';

	let { data } = $props();
	const app = $derived(page.params.app ?? '');
	const name = $derived(page.params.name ?? '');
</script>

<svelte:head><title>{name} – ServiceLater</title></svelte:head>

{#key `${app}/${name}`}
	<DefinitionEditor
		kind="notification"
		{app}
		{name}
		noun="notification template"
		list={{ href: '/admin/notifications', label: 'Notifications' }}
		title={() => name}
		canEdit={can(data.user, P.rulesEdit)}
		permission="rules:edit"
		blank={() => blankNotification(name)}
	>
		{#snippet form({ value, readonly, options }: { value: NotificationDef; readonly: boolean; options: unknown })}
			<NotificationForm {value} {readonly} options={options as NotificationOptions | null} />
		{/snippet}
	</DefinitionEditor>
{/key}
