import { apiFetch, type ApiError } from '$lib/server/api';
import { fail, redirect } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';
import type { AdminClientLite } from '../../invoices/types';

interface ProductOption {
	id: number;
	name: string;
	type: string;
	configurable: boolean;
	hidden: boolean;
}

/** orders.OrderQuote JSON tags. */
interface OrderQuote {
	items: {
		description: string;
		normal_amount: number;
		amount: number;
		tax_rate: number;
		renewal_amount: number | null;
	}[];
	subtotal: number;
	tax_total: number;
	tax_inclusive: boolean;
	total: number;
}

export const load: PageServerLoad = async (event) => {
	const search = (event.url.searchParams.get('client_search') ?? '').trim();
	const [clientsRes, productsRes] = await Promise.all([
		apiFetch<AdminClientLite[]>(event, '/api/v1/admin/clients', {
			query: { search: search || undefined, per_page: 20, page: 1 }
		}),
		apiFetch<ProductOption[]>(event, '/api/v1/admin/products', {
			query: { page: 1, per_page: 1000 }
		})
	]);
	return {
		clientSearch: search,
		clients: clientsRes.data ?? [],
		// Domains are ordered by name and TLD price, not as a product.
		products: (productsRes.data ?? []).filter((p) => p.type !== 'domain'),
		loadError: clientsRes.error?.message ?? productsRes.error?.message ?? null
	};
};

/** "items[1].domain is required" reads as "Item 2 domain is required". */
function explain(error: ApiError | null): string {
	const details = (error?.details ?? []) as { field: string; message: string }[];
	const lines = details.map((d) => {
		const field = d.field
			.replace(/^items\[(\d+)\]\.?/, (_, i) => `Item ${Number(i) + 1} `)
			.replace('order_item_request.', '')
			.replaceAll('_', ' ');
		return `${field}: ${d.message}`;
	});
	return [error?.message ?? 'The API did not answer.', ...lines].join(' · ');
}

/** The page builds the API body itself; the API validates it. */
function parseOrder(form: FormData): Record<string, unknown> | null {
	try {
		return JSON.parse(String(form.get('order_json') ?? '')) as Record<string, unknown>;
	} catch {
		return null;
	}
}

export const actions: Actions = {
	quote: async (event) => {
		const form = await event.request.formData();
		const order = parseOrder(form);
		if (!order) return fail(400, { errorMessage: 'The order could not be read.' });

		const res = await apiFetch<OrderQuote>(event, '/api/v1/admin/orders/quote', {
			method: 'POST',
			body: order
		});
		if (!res.data) return fail(res.status || 500, { errorMessage: explain(res.error) });
		return { quote: res.data, quotedFor: String(form.get('order_json')) };
	},

	create: async (event) => {
		const form = await event.request.formData();
		const order = parseOrder(form);
		if (!order) return fail(400, { errorMessage: 'The order could not be read.' });

		const res = await apiFetch<{ order: { id: number } }>(event, '/api/v1/admin/orders', {
			method: 'POST',
			body: { ...order, notes: String(form.get('notes') ?? '').trim() }
		});
		if (!res.data) return fail(res.status || 500, { errorMessage: explain(res.error) });
		redirect(303, `/admin/orders/${res.data.order.id}`);
	}
};
