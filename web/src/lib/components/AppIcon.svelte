<script lang="ts">
	/**
	 * An icon from the fixed set apps may name (lib/icons.ts, apps.Icons): an app section's or a catalog item's. Drawn
	 * here in one style (24 grid, 1.75 stroke, the text colour), so nothing loads from an app. An unknown name draws the
	 * question mark.
	 */
	let { name, size = 24 }: { name?: string; size?: number } = $props();
</script>

<svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
	{#if name === 'alert'}
		<path d="M12 3.5 2.5 20h19z" /><path d="M12 10v4.5M12 17.5h.01" />
	{:else if name === 'arrows'}
		<path d="M4 8h13l-3-3M20 16H7l3 3" />
	{:else if name === 'inbox'}
		<path d="M3 13.5 5.5 5h13l2.5 8.5V19H3z" /><path d="M3 13.5h5l1.5 2.5h5l1.5-2.5h5" />
	{:else if name === 'bug'}
		<rect x="7" y="8" width="10" height="12" rx="5" /><path d="M12 11v9M9 5l1.5 3M15 5l-1.5 3M3 12h4M17 12h4M4 18l3-1.5M20 18l-3-1.5M4 6l3 2.5M20 6l-3 2.5" />
	{:else if name === 'checklist'}
		<path d="m4 6 1.5 1.5L8 5M4 12l1.5 1.5L8 11M4 18l1.5 1.5L8 17M11 6.5h9M11 12.5h9M11 18.5h9" />
	{:else if name === 'book'}
		<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v15H6.5A2.5 2.5 0 0 0 4 20.5z" /><path d="M4 20.5A2.5 2.5 0 0 1 6.5 18H20v3H6.5M9 7.5h7" />
	{:else if name === 'database'}
		<ellipse cx="12" cy="5.5" rx="7.5" ry="2.5" /><path d="M4.5 5.5v13c0 1.4 3.4 2.5 7.5 2.5s7.5-1.1 7.5-2.5v-13M4.5 12c0 1.4 3.4 2.5 7.5 2.5s7.5-1.1 7.5-2.5" />
	{:else if name === 'calendar'}
		<rect x="3.5" y="5" width="17" height="15.5" rx="1.5" /><path d="M3.5 10h17M8 3v4M16 3v4M8 14h.01M12 14h.01M16 14h.01M8 17.5h.01M12 17.5h.01" />
	{:else if name === 'laptop'}
		<rect x="4" y="5" width="16" height="11" rx="1.5" /><path d="M2 19h20" />
	{:else if name === 'phone'}
		<rect x="7" y="2.5" width="10" height="19" rx="2" /><path d="M11 18.5h2" />
	{:else if name === 'monitor'}
		<rect x="3" y="4" width="18" height="12" rx="1.5" /><path d="M9 20h6M12 16v4" />
	{:else if name === 'printer'}
		<path d="M7 9V3h10v6" /><rect x="3" y="9" width="18" height="8" rx="1.5" /><path d="M7 14h10v7H7z" />
	{:else if name === 'software'}
		<rect x="3" y="4" width="18" height="16" rx="2" /><path d="M3 9h18M9 12.5l-2.5 2.5L9 17.5M15 12.5l2.5 2.5-2.5 2.5" />
	{:else if name === 'server'}
		<rect x="4" y="3" width="16" height="7" rx="1.5" /><rect x="4" y="14" width="16" height="7" rx="1.5" /><path d="M8 6.5h.01M8 17.5h.01" />
	{:else if name === 'network'}
		<circle cx="12" cy="5" r="2.5" /><circle cx="5" cy="19" r="2.5" /><circle cx="19" cy="19" r="2.5" /><path d="M12 7.5v4M12 11.5 6.5 17M12 11.5l5.5 5.5" />
	{:else if name === 'globe'}
		<circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3z" />
	{:else if name === 'key'}
		<circle cx="8" cy="15" r="4" /><path d="M11 12 20 3M17 6l3 3M14.5 8.5l2 2" />
	{:else if name === 'lock'}
		<rect x="4.5" y="10.5" width="15" height="10" rx="1.5" /><path d="M8 10.5V7a4 4 0 0 1 8 0v3.5M12 14.5v2.5" />
	{:else if name === 'shield'}
		<path d="M12 3l8 3v6c0 4.5-3.2 7.6-8 9-4.8-1.4-8-4.5-8-9V6z" /><path d="m8.5 12 2.5 2.5 4.5-5" />
	{:else if name === 'person'}
		<circle cx="12" cy="8" r="4" /><path d="M4 21c0-4 3.6-6.5 8-6.5s8 2.5 8 6.5" />
	{:else if name === 'people'}
		<circle cx="9" cy="8.5" r="3.5" /><path d="M2.5 20c0-3.5 2.9-5.5 6.5-5.5s6.5 2 6.5 5.5M15.5 5.2a3.5 3.5 0 0 1 0 6.6M18 14.8c2.1.6 3.5 2.3 3.5 5.2" />
	{:else if name === 'building'}
		<path d="M4 21V4h11v17M15 9h5v12M2 21h20M8 8h3M8 12h3M8 16h3" />
	{:else if name === 'briefcase'}
		<rect x="3" y="7" width="18" height="13" rx="1.5" /><path d="M9 7V5a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 5v2M3 12.5h18M11 12.5v2h2v-2" />
	{:else if name === 'box'}
		<path d="m3 7 9-4 9 4v10l-9 4-9-4z" /><path d="m3 7 9 4 9-4M12 11v10" />
	{:else if name === 'truck'}
		<path d="M2.5 6h11v10h-11zM13.5 9.5h4l3 3.5V16h-7" /><circle cx="6.5" cy="17.5" r="1.8" /><circle cx="17" cy="17.5" r="1.8" />
	{:else if name === 'receipt'}
		<path d="M5 3h14v18l-2.3-1.5L14.3 21 12 19.5 9.7 21l-2.4-1.5L5 21z" /><path d="M8.5 8h7M8.5 11.5h7M8.5 15h4" />
	{:else if name === 'chart'}
		<path d="M3.5 20.5h17M6.5 17v-5M11 17V7M15.5 17v-7M20 17V4" />
	{:else if name === 'wrench'}
		<path d="M15.5 3.5a5 5 0 0 0-4.6 6.9L3.6 17.7a1.9 1.9 0 0 0 2.7 2.7l7.3-7.3a5 5 0 0 0 6.9-4.6l-3 3-2.9-.6-.6-2.9z" />
	{:else if name === 'lightbulb'}
		<path d="M9 17.5h6M10 21h4M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2v1.6h5v-1.6c0-.8.4-1.5 1-2A6 6 0 0 0 12 3z" />
	{:else if name === 'heart'}
		<path d="M12 20s-8-4.6-8-10.4A4.4 4.4 0 0 1 12 7a4.4 4.4 0 0 1 8 2.6C20 15.4 12 20 12 20z" />
	{:else}
		<circle cx="12" cy="12" r="9" /><path d="M9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.6.3-1 .8-1 1.5V14M12 17.5h.01" />
	{/if}
</svg>
