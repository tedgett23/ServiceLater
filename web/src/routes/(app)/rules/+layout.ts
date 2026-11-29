import { redirect } from '@sveltejs/kit';
import { can, P } from '$lib/types';

// Rules are read by those who follow workflows and changed by those who may edit rules.
export const load = async ({ parent }) => {
	const { user } = await parent();
	if (!can(user, P.workflowsReadAll) && !can(user, P.rulesEdit)) redirect(307, '/tickets');
	return { user };
};
