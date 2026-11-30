<script lang="ts">
	import AppIcon from './AppIcon.svelte';

	/** A catalog item's picture, from the set apps may name (lib/icons.ts, apps.Icons). */
	let { name, size = 24 }: { name?: string; size?: number } = $props();
</script>

<AppIcon {name} {size} />
