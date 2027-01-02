import { apiFetch } from '$lib/server/api';
import { fail, redirect } from '@sveltejs/kit';
import {
	parseSchedule,
	type PriceSchedule,
	type PriceTargets,
	type ScheduledPromo
} from '../schedule';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async (event) => {
	const [res, promosRes] = await Promise.all([
		apiFetch<PriceTargets>(event, '/api/v1/admin/price-schedules/targets'),
		apiFetch<ScheduledPromo[]>(event, '/api/v1/admin/scheduled-promos')
	]);
	return {
		targets: res.data,
		promos: promosRes.data ?? [],
		loadError: res.error?.message ?? null
	};
};

export const actions: Actions = {
	default: async (event) => {
		const parsed = parseSchedule(await event.request.formData());
		if ('error' in parsed) return fail(400, { errorMessage: parsed.error });
		const res = await apiFetch<PriceSchedule>(event, '/api/v1/admin/price-schedules', {
			method: 'POST',
			body: parsed.body
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 400, { errorMessage: res.error.message });
		}
		redirect(303, '/admin/price-schedules');
	}
};
