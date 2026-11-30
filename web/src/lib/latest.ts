/**
 * Tells a response whether it is still wanted. Each scope (a section, or the queue) takes a ticket before it asks and
 * keeps the answer only while that ticket is the latest for the scope, so a slow response for what was showing
 * before cannot overwrite the current numbers.
 */
export class Latest {
	private n = new Map<string, number>();

	take(scope: string): number {
		const next = (this.n.get(scope) ?? 0) + 1;
		this.n.set(scope, next);
		return next;
	}

	holds(scope: string, ticket: number): boolean {
		return this.n.get(scope) === ticket;
	}
}
