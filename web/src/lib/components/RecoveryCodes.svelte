<script lang="ts">
	/** Recovery codes, shown once: each signs in once in place of a code, if the authenticator is lost. */
	let { codes }: { codes: string[] } = $props();
	let copied = $state(false);

	async function copy() {
		try {
			await navigator.clipboard.writeText(codes.join('\n'));
			copied = true;
		} catch {
			copied = false;
		}
	}
</script>

<div class="codes">
	<p>Keep these recovery codes somewhere safe. Each one signs you in once if you lose your authenticator. They are not shown again.</p>
	<ul aria-label="Recovery codes">
		{#each codes as c (c)}<li><code>{c}</code></li>{/each}
	</ul>
	<button class="btn" type="button" onclick={copy}>{copied ? 'Copied' : 'Copy codes'}</button>
</div>

<style>
	.codes {
		display: grid;
		gap: 0.6rem;
		justify-items: start;
	}
	p {
		margin: 0;
		font-size: 0.875rem;
		color: var(--ink-2);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0.6rem 0.8rem;
		display: grid;
		grid-template-columns: repeat(2, auto);
		gap: 0.3rem 1.5rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--raised);
	}
	code {
		font-family: var(--font-mono);
	}
</style>
