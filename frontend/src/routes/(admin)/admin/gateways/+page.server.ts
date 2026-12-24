import { apiFetch } from '$lib/server/api';
import { fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';

/** One manual-gateway bank account row - adminops.BankAccountInput/ports.BankAccount JSON tags. */
interface BankAccount {
	bank_name: string;
	account_number: string;
	account_holder: string;
}

/** One setting of a gateway plugin - pluginconfig.FieldState. */
export interface GatewayField {
	key: string;
	label: string;
	help: string;
	required: boolean;
	secret: boolean;
	multiline: boolean;
	multiple: boolean;
	options: { value: string; label: string }[] | null;
	value: string;
	/** A value exists, saved here or in the environment. */
	set: boolean;
	/** The value is saved here, so it can be cleared. */
	stored: boolean;
}

/** adminops.GatewayConfig. */
export interface Gateway {
	id: string;
	name: string;
	configured: boolean;
	fields: GatewayField[];
}

/** GET /admin/gateways response - adminops.GatewaysConfig. */
interface GatewaysConfig {
	gateways: Gateway[];
	manual: ManualConfig;
}

export interface ManualConfig {
	enabled: boolean;
	accounts: BankAccount[];
	instructions: string;
}

function normalizeManual(cfg: GatewaysConfig | null | undefined): ManualConfig {
	return {
		enabled: cfg?.manual?.enabled ?? false,
		accounts: cfg?.manual?.accounts ?? [],
		instructions: cfg?.manual?.instructions ?? ''
	};
}

export const load: PageServerLoad = async (event) => {
	const res = await apiFetch<GatewaysConfig>(event, '/api/v1/admin/gateways');

	return {
		gateways: res.data?.gateways ?? [],
		manual: normalizeManual(res.data),
		errorMessage: res.error?.message ?? null
	};
};

export const actions: Actions = {
	// GatewayForm.svelte names its inputs "value:<key>", "secret:<key>" and
	// "clear:<key>". A secret left blank is not sent, which keeps the saved one.
	gateway: async (event) => {
		const form = await event.request.formData();
		const gateway = String(form.get('gateway') ?? '');
		const values: Record<string, string> = {};
		for (const name of new Set(form.keys())) {
			const [kind, key] = name.split(':');
			if (!key) continue;
			const value = form.getAll(name).map(String).filter(Boolean).join(',');
			if (kind === 'value' || (kind === 'secret' && value)) values[key] = value;
			else if (kind === 'clear') values[key] = '';
		}

		const res = await apiFetch(event, `/api/v1/admin/gateways/${encodeURIComponent(gateway)}`, {
			method: 'PUT',
			body: { values }
		});
		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: gateway,
				errorMessage: res.error.message
			});
		}

		return { success: true, action: gateway };
	},

	manual: async (event) => {
		const form = await event.request.formData();
		const enabled = form.get('enabled') === 'on';
		const instructions = String(form.get('instructions') ?? '').trim();

		// Bank account rows arrive as repeated indexed fields
		// (bank_name_0/account_number_0/account_holder_0, ...) - see
		// +page.svelte's dynamic row add/remove. Blank rows are dropped.
		const accounts: BankAccount[] = [];
		for (let i = 0; form.has(`bank_name_${i}`); i++) {
			const bankName = String(form.get(`bank_name_${i}`) ?? '').trim();
			const accountNumber = String(form.get(`account_number_${i}`) ?? '').trim();
			const accountHolder = String(form.get(`account_holder_${i}`) ?? '').trim();
			if (bankName || accountNumber || accountHolder) {
				accounts.push({
					bank_name: bankName,
					account_number: accountNumber,
					account_holder: accountHolder
				});
			}
		}

		const res = await apiFetch(event, '/api/v1/admin/gateways/manual', {
			method: 'PUT',
			body: { enabled, accounts, instructions }
		});

		if (res.error) {
			return fail(res.status >= 400 ? res.status : 500, {
				action: 'manual',
				errorMessage: res.error.message,
				enabled,
				instructions
			});
		}

		return { success: true, action: 'manual' };
	}
};
