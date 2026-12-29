import { clientNamesFor } from '$lib/server/adminNames';
import { apiFetch } from '$lib/server/api';
import { parseTaxRate, TAX_RATE_ERROR } from '$lib/taxRate';
import { error, fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';

/** Admin domain detail - domain.Domain JSON tags (+ optional joined display fields). */
interface AdminDomain {
	id: number;
	client_id: number;
	registrar_id: number;
	name: string;
	status: string;
	registration_date: string | null;
	expiry_date: string | null;
	next_due_date: string | null;
	recurring_amount: number;
	/** Percent; null = the TLD's rate, 0 = no tax. */
	tax_rate: number | null;
	billing_cycle: string;
	auto_renew: boolean;
	nameservers: string[] | null;
	id_protection: boolean;
	created_at: string;
	updated_at: string;
	client_name?: string;
	registrar_name?: string;
	/** `order_id` is set once the registrar has the order. */
	registrar_meta: { order_id?: string } | null;
	/** Registrar document/verification lifecycle (domain.Domain JSON tags). */
	document_required: boolean;
	verification_status: '' | 'waiting' | 'verifying' | 'document_validating' | 'active';
	status_reason: string;
	document_rejected_at: string | null;
	registrar_refundable: boolean;
	refund_amount: number;
	refunded_at: string | null;
	verification_deadlines: {
		kind: 'documents' | 'email';
		upload_by?: string;
		suspend_on: string;
		delete_on?: string;
	} | null;
}

/** POST /admin/domains/:id/renew may return the created renewal invoice. */
interface RenewResult {
	id?: number;
	invoice_id?: number;
	invoice_number?: string;
}

export const load: PageServerLoad = async (event) => {
	const res = await apiFetch<AdminDomain>(event, `/api/v1/admin/domains/${event.params.id}`);
	if (res.error || !res.data) {
		error(res.status >= 400 ? res.status : 500, res.error?.message ?? 'error');
	}
	const clientName = (await clientNamesFor(event, [res.data.client_id])).get(res.data.client_id);
	return { domain: clientName ? { ...res.data, client_name: clientName } : res.data };
};

export const actions: Actions = {
	sync: async (event) => {
		const res = await apiFetch<unknown>(event, `/api/v1/admin/domains/${event.params.id}/sync`, {
			method: 'POST'
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'sync',
				errorMessage: res.error.message
			});
		}
		return { success: true, action: 'sync' };
	},

	renew: async (event) => {
		const res = await apiFetch<RenewResult>(
			event,
			`/api/v1/admin/domains/${event.params.id}/renew`,
			{ method: 'POST' }
		);
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'renew',
				errorMessage: res.error.message
			});
		}
		return {
			success: true,
			action: 'renew',
			invoiceId: res.data?.invoice_id ?? res.data?.id ?? null
		};
	},

	/** Queue a registration or transfer again, with a new EPP code if one is given. */
	register: async (event) => {
		const path = `/api/v1/admin/domains/${event.params.id}`;
		const eppCode = String((await event.request.formData()).get('epp_code') ?? '').trim();
		let res = eppCode
			? await apiFetch<unknown>(event, path, { method: 'PATCH', body: { epp_code: eppCode } })
			: null;
		if (!res?.error) {
			res = await apiFetch<unknown>(event, `${path}/register`, { method: 'POST' });
		}
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'register',
				errorMessage: res.error.message
			});
		}
		return { success: true, action: 'register' };
	},

	/** Credit the client what they paid for a rejected/cancelled domain. */
	refund: async (event) => {
		const form = await event.request.formData();
		const amountRaw = String(form.get('amount') ?? '').trim();
		const reason = String(form.get('reason') ?? '').trim();

		const body: Record<string, unknown> = {};
		if (amountRaw !== '') {
			const amount = Number(amountRaw);
			if (!Number.isInteger(amount) || amount <= 0) {
				return fail(400, {
					action: 'refund',
					errorMessage: 'Refund amount must be a whole number of rupiah greater than zero.'
				});
			}
			body.amount = amount;
		}
		if (reason) body.reason = reason;

		const res = await apiFetch<unknown>(event, `/api/v1/admin/domains/${event.params.id}/refund`, {
			method: 'POST',
			body
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'refund',
				errorMessage: res.error.message
			});
		}
		return { success: true, action: 'refund' };
	},

	nameservers: async (event) => {
		const form = await event.request.formData();
		const nameservers: string[] = [];
		for (const key of ['ns1', 'ns2', 'ns3', 'ns4']) {
			const v = String(form.get(key) ?? '').trim();
			if (v) nameservers.push(v);
		}
		if (nameservers.length < 2) {
			return fail(400, { action: 'nameservers', errorKey: 'adminops.domains.nsRequired' });
		}

		const res = await apiFetch<unknown>(event, `/api/v1/admin/domains/${event.params.id}`, {
			method: 'PATCH',
			body: { nameservers }
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'nameservers',
				errorMessage: res.error.message
			});
		}
		return { success: true, action: 'nameservers' };
	},

	settings: async (event) => {
		const form = await event.request.formData();
		const status = String(form.get('status') ?? '').trim();
		const autoRenew = form.get('auto_renew') === 'on';

		const taxRate = parseTaxRate(form);
		if (Number.isNaN(taxRate)) {
			return fail(400, { action: 'settings', errorMessage: TAX_RATE_ERROR });
		}

		const body: Record<string, unknown> = { auto_renew: autoRenew, tax_rate: taxRate };
		if (status) body.status = status;
		// Billing fields (added for manually-recorded existing domains): the
		// backend treats an absent field as untouched and an empty date string
		// as "clear", so always send whatever the form carries.
		for (const key of ['registration_date', 'expiry_date', 'next_due_date'] as const) {
			const v = form.get(key);
			if (v !== null) body[key] = String(v).trim();
		}
		const amountRaw = form.get('recurring_amount');
		if (amountRaw !== null && String(amountRaw).trim() !== '') {
			const amount = Math.trunc(Number(amountRaw));
			if (Number.isFinite(amount) && amount >= 0) body.recurring_amount = amount;
		}
		const cycle = String(form.get('billing_cycle') ?? '').trim();
		if (cycle) body.billing_cycle = cycle;

		const res = await apiFetch<unknown>(event, `/api/v1/admin/domains/${event.params.id}`, {
			method: 'PATCH',
			body
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'settings',
				errorMessage: res.error.message
			});
		}
		return { success: true, action: 'settings' };
	}
};
