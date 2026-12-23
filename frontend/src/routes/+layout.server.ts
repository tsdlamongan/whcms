import { loadBrand } from '$lib/server/captcha';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async (event) => {
	return {
		user: event.locals.user,
		locale: event.locals.locale,
		brand: await loadBrand(event)
	};
};
