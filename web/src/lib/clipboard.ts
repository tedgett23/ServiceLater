/**
 * Copies text to the clipboard, and says whether it worked.
 *
 * `navigator.clipboard` exists only in a secure context (HTTPS or localhost). An instance opened at
 * http://<host>:8080, as a fresh install is, has none, and every Copy button did nothing there. Without it, a
 * hidden textarea is selected and copied with `execCommand('copy')`, which still works over plain HTTP from a
 * click.
 */
export async function copyText(text: string): Promise<boolean> {
	if (navigator.clipboard && window.isSecureContext) {
		try {
			await navigator.clipboard.writeText(text);
			return true;
		} catch {
			// Refused (permissions, an unfocused document): try the older way.
		}
	}
	const area = document.createElement('textarea');
	area.value = text;
	area.setAttribute('readonly', '');
	area.style.position = 'fixed';
	area.style.top = '0';
	area.style.left = '0';
	area.style.opacity = '0';
	// Keep focus where it is for screen readers: put it back after copying.
	const active = document.activeElement as HTMLElement | null;
	document.body.appendChild(area);
	area.select();
	let ok = false;
	try {
		ok = document.execCommand('copy');
	} catch {
		ok = false;
	}
	area.remove();
	active?.focus?.();
	return ok;
}
