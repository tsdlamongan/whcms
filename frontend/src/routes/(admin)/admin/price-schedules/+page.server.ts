import { apiFetch } from '$lib/server/api';
import { fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import type { PriceSchedule } from './schedule';

export const load: PageServerLoad = async (event) => {
	const q = event.url.searchParams;
	const page = Math.max(1, Number(q.get('page')) || 1);
	const perPage = Math.min(1000, Math.max(1, Number(q.get('per_page')) || 10));

	const res = await apiFetch<PriceSchedule[]>(event, '/api/v1/admin/price-schedules', {
		query: { page, per_page: perPage }
	});
	return {
		schedules: res.data ?? [],
		meta: res.meta,
		listError: res.error ? res.error.message : null,
		page,
		perPage
	};
};

export const actions: Actions = {
	delete: async (event) => {
		const id = Number((await event.request.formData()).get('id'));
		if (!id) return fail(400, { errorMessage: 'Invalid schedule id.' });
		const res = await apiFetch(event, `/api/v1/admin/price-schedules/${id}`, { method: 'DELETE' });
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 400, { errorMessage: res.error.message });
		}
		return { success: true };
	}
};
