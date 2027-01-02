import { apiFetch } from '$lib/server/api';
import { error as kitError, fail } from '@sveltejs/kit';
import {
	parseSchedule,
	type PriceSchedule,
	type PriceTargets,
	type ScheduledPromo
} from '../schedule';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async (event) => {
	const [scheduleRes, targetsRes, promosRes] = await Promise.all([
		apiFetch<PriceSchedule>(event, `/api/v1/admin/price-schedules/${event.params.id}`),
		apiFetch<PriceTargets>(event, '/api/v1/admin/price-schedules/targets'),
		apiFetch<ScheduledPromo[]>(event, '/api/v1/admin/scheduled-promos')
	]);
	if (scheduleRes.status === 404) kitError(404, 'Price schedule not found');
	return {
		schedule: scheduleRes.data,
		targets: targetsRes.data,
		promos: promosRes.data ?? [],
		loadError: scheduleRes.error?.message ?? targetsRes.error?.message ?? null
	};
};

export const actions: Actions = {
	save: async (event) => {
		const parsed = parseSchedule(await event.request.formData());
		if ('error' in parsed) return fail(400, { errorMessage: parsed.error });
		const res = await apiFetch(event, `/api/v1/admin/price-schedules/${event.params.id}`, {
			method: 'PUT',
			body: parsed.body
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 400, { errorMessage: res.error.message });
		}
		return { success: true };
	}
};
