import { jakartaToISO } from '$lib/snipe';
import type { BillingCycle } from '$lib/stores/cart.svelte';

export type ScheduleStatus = 'scheduled' | 'active' | 'ended' | 'applied';

/** domain.PriceScheduleItem JSON tags: a product per cycle or an extension per years. */
export interface ScheduleItem {
	product_id?: number;
	cycle?: BillingCycle;
	tld_pricing_id?: number;
	years?: number;
	price: number;
}

/** catalog.PriceScheduleResponse JSON tags. */
export interface PriceSchedule {
	id: number;
	name: string;
	starts_at: string;
	/** null = a permanent change. */
	ends_at: string | null;
	apply_to_renewals: boolean;
	applied_at: string | null;
	item_count: number;
	items?: ScheduleItem[];
	status: ScheduleStatus;
}

/** catalog.PriceTargets JSON tags. */
export interface PriceTargets {
	products: {
		product_id: number;
		name: string;
		hidden: boolean;
		cycle: BillingCycle;
		price: number;
	}[];
	tlds: { tld_pricing_id: number; tld: string; active: boolean; years: number; price: number }[];
}

/** domain.ScheduledPromo JSON tags: one price of a promotion that has not ended. */
export interface ScheduledPromo extends ScheduleItem {
	schedule_id: number;
	name: string;
	starts_at: string;
	ends_at: string;
}

export const CYCLE_LABEL: Record<BillingCycle, string> = {
	one_time: 'One Time',
	monthly: 'Monthly',
	quarterly: 'Quarterly',
	semiannually: 'Semi-Annually',
	annually: 'Annually',
	biennially: 'Biennially'
};

/** The promotions clients see now. The API lists them first to start first; for
 *  one price the last one to start wins. */
export function runningPromos(promos: ScheduledPromo[]): ScheduledPromo[] {
	const started = promos.filter((p) => Date.parse(p.starts_at) <= Date.now());
	return [...new Map(started.map((p) => [fieldName(p), p])).values()];
}

export const STATUS_LABEL: Record<ScheduleStatus, string> = {
	scheduled: 'Scheduled',
	active: 'Active',
	ended: 'Ended',
	applied: 'Applied'
};

/** hp-badge colour per status. */
export const STATUS_BADGE: Record<ScheduleStatus, string> = {
	scheduled: 'pending',
	active: 'active',
	ended: 'inactive',
	applied: 'suspended'
};

/** Form field name of one price; parseSchedule reads it back. */
export function fieldName(item: Omit<ScheduleItem, 'price'>): string {
	return item.product_id !== undefined
		? `price:product:${item.product_id}:${item.cycle}`
		: `price:tld:${item.tld_pricing_id}:${item.years}`;
}

export interface ScheduleBody {
	name: string;
	starts_at: string;
	ends_at: string | null;
	apply_to_renewals: boolean;
	items: ScheduleItem[];
}

/** Reads the schedule form into the API body, or returns what is wrong with it. */
export function parseSchedule(form: FormData): { body: ScheduleBody } | { error: string } {
	const name = String(form.get('name') ?? '').trim();
	const starts = jakartaToISO(String(form.get('starts_at') ?? ''));
	const rawEnds = String(form.get('ends_at') ?? '').trim();
	const ends = rawEnds ? jakartaToISO(rawEnds) : null;
	if (!name) return { error: 'Enter a name.' };
	if (!starts) return { error: 'Enter the start date and time.' };
	if (ends === undefined) return { error: 'Enter a valid end date and time, or leave it blank.' };

	const items: ScheduleItem[] = [];
	for (const [key, value] of form) {
		const [prefix, kind, id, term] = key.split(':');
		const raw = String(value).trim();
		if (prefix !== 'price' || raw === '') continue;
		const price = Number(raw);
		if (!Number.isInteger(price) || price < 0) {
			return { error: `"${raw}" is not a valid price. Use whole rupiah, 0 or more.` };
		}
		items.push(
			kind === 'product'
				? { product_id: Number(id), cycle: term as BillingCycle, price }
				: { tld_pricing_id: Number(id), years: Number(term), price }
		);
	}
	if (items.length === 0) return { error: 'Enter at least one new price.' };

	return {
		body: {
			name,
			starts_at: starts,
			ends_at: ends,
			apply_to_renewals: form.get('apply_to_renewals') !== null,
			items
		}
	};
}
