import { apiFetch } from '$lib/server/api';
import { fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';

/** adminops.PluginInfo. */
export interface PluginInfo {
	kind: 'gateway' | 'server';
	id: string;
	name: string;
	description: string;
	author: string;
	url: string;
	installed: boolean;
}

export const load: PageServerLoad = async (event) => {
	const res = await apiFetch<PluginInfo[]>(event, '/api/v1/admin/plugins');
	return { plugins: res.data ?? [], errorMessage: res.error?.message ?? null };
};

export const actions: Actions = {
	set: async (event) => {
		const form = await event.request.formData();
		const kind = encodeURIComponent(String(form.get('kind') ?? ''));
		const id = encodeURIComponent(String(form.get('id') ?? ''));
		const res = await apiFetch(event, `/api/v1/admin/plugins/${kind}/${id}`, {
			method: 'PUT',
			body: { installed: form.get('installed') === 'true' }
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, { errorMessage: res.error.message });
		}
		return { success: true };
	}
};
