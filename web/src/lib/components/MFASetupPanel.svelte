<script lang="ts">
	import type { MFASetup } from '$lib/session.svelte';

	/** A new authenticator secret: its QR code to scan, and the secret to type for an app that cannot scan. */
	let { setup }: { setup: MFASetup } = $props();
	const spaced = $derived(setup.secret.replace(/(.{4})/g, '$1 ').trim());
</script>

<div class="setup">
	<ol>
		<li>Open an authenticator app (Google Authenticator, Microsoft Authenticator, 1Password, Authy…).</li>
		<li>Scan this code, or enter the key by hand.</li>
		<li>Type the six-digit code it shows.</li>
	</ol>
	{#if setup.qr}<img class="qr" src={setup.qr} alt="QR code for your authenticator app" width="180" height="180" />{/if}
	<p class="key">Key: <code aria-label="Key to enter by hand">{spaced}</code></p>
</div>

<style>
	.setup {
		display: grid;
		gap: 0.6rem;
		justify-items: start;
	}
	ol {
		margin: 0;
		padding-left: 1.2rem;
		color: var(--ink-2);
		font-size: 0.875rem;
		display: grid;
		gap: 0.2rem;
	}
	.qr {
		/* Always on white: phones read dark modules on a light ground. */
		background: white;
		padding: 8px;
		border-radius: var(--radius);
		border: 1px solid var(--rule);
		image-rendering: pixelated;
	}
	.key {
		margin: 0;
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	code {
		font-family: var(--font-mono);
		color: var(--ink);
		overflow-wrap: anywhere;
	}
</style>
