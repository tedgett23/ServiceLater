<script lang="ts">
	/** A workflow step's icon, by its type (and `trigger` for what starts a workflow). Stroke drawn in currentColor. */
	let { type, size = 18 }: { type: string; size?: number } = $props();

	const paths: Record<string, string> = {
		script: 'M8 7l-5 5 5 5M16 7l5 5-5 5',
		set: 'M4 7h10M4 12h16M4 17h7M17 4v6M14 7h6',
		'http.request': 'M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18M12 3a9 9 0 1 1 0 18a9 9 0 0 1 0-18',
		query: 'M11 5a6 6 0 1 1 0 12a6 6 0 0 1 0-12M20 20l-4.5-4.5',
		'record.create': 'M6 3h9l4 4v14H6zM12 10v7M8.5 13.5h7',
		'record.update': 'M4 20h4L19 9l-4-4L4 16zM13.5 6.5l4 4',
		'record.transition': 'M4 12h14M13 6l6 6-6 6',
		'comment.add': 'M4 5h16v11H9l-5 4z',
		'task.create': 'M5 5h14v14H5zM8.5 12l2.5 2.5 4.5-5',
		condition: 'M6 3v6a6 6 0 0 0 6 6h6M15 12l3 3-3 3M6 21v-6',
		wait: 'M12 3a9 9 0 1 1 0 18a9 9 0 0 1 0-18M12 7v5l3 2',
		foreach: 'M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01',
		subflow: 'M4 4h7v7H4zM13 13h7v7h-7zM7.5 11v5.5H13',
		repeat: 'M17 2l3 3-3 3M3 11V9a4 4 0 0 1 4-4h13M7 22l-3-3 3-3M21 13v2a4 4 0 0 1-4 4H4',
		end: 'M5 21V4h11l-2 4 2 4H5',
		approval: 'M5 12l5 5 9-10',
		notify: 'M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0',
		trigger: 'M13 2L4 14h7l-1 8 9-12h-7z'
	};
	const d = $derived(paths[type] ?? paths.script);
</script>

<svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
	<path {d} />
</svg>
