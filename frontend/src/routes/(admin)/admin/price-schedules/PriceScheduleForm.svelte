<script lang="ts">
	import { enhance } from '$app/forms';
	import DateText from '$lib/components/DateText.svelte';
	import MoneyText from '$lib/components/MoneyText.svelte';
	import { isoToJakarta, jakartaToISO } from '$lib/snipe';
	import { untrack } from 'svelte';
	import {
		CYCLE_LABEL,
		fieldName,
		type PriceSchedule,
		type PriceTargets,
		type ScheduledPromo
	} from './schedule';

	interface Props {
		targets: PriceTargets;
		/** Every promotion that has not ended, to point out overlaps. */
		promos: ScheduledPromo[];
		/** null -> create mode. */
		schedule?: PriceSchedule | null;
		errorText?: string | null;
		submitLabel: string;
		onSuccess?: () => void;
	}

	let {
		targets,
		promos,
		schedule = null,
		errorText = null,
		submitLabel,
		onSuccess
	}: Props = $props();

	let name = $state(untrack(() => schedule?.name ?? ''));
	let startsAt = $state(untrack(() => isoToJakarta(schedule?.starts_at)));
	let endsAt = $state(untrack(() => isoToJakarta(schedule?.ends_at)));
	let renewals = $state(untrack(() => schedule?.apply_to_renewals ?? false));
	let prices = $state<Record<string, number | null>>(
		untrack(() =>
			Object.fromEntries((schedule?.items ?? []).map((item) => [fieldName(item), item.price]))
		)
	);
	let filter = $state('');
	let submitting = $state(false);

	const applied = $derived(schedule?.status === 'applied');

	// Prices that are already in the schedule come first, so an edit does not
	// start with a search.
	const rows = untrack(() =>
		[
			...targets.products.map((p) => ({
				field: fieldName({ product_id: p.product_id, cycle: p.cycle }),
				label: p.name,
				note: p.hidden ? 'hidden' : '',
				term: CYCLE_LABEL[p.cycle],
				price: p.price
			})),
			...targets.tlds.map((t) => ({
				field: fieldName({ tld_pricing_id: t.tld_pricing_id, years: t.years }),
				label: `.${t.tld}`,
				note: t.active ? '' : 'inactive',
				term: `Registration, ${t.years} year${t.years === 1 ? '' : 's'}`,
				price: t.price
			}))
		].sort((a, b) => Number(b.field in prices) - Number(a.field in prices))
	);
	const needle = $derived(filter.trim().toLowerCase());
	const matches = (row: (typeof rows)[number]) =>
		`${row.label} ${row.term}`.toLowerCase().includes(needle);
	const shown = $derived(rows.filter(matches).length);
	const hasPrice = (field: string) => prices[field] !== null && prices[field] !== undefined;
	const changed = $derived(rows.filter((r) => hasPrice(r.field)).length);

	/** Other promotions on the prices filled in here, at an overlapping time. */
	const overlaps = $derived.by(() => {
		const out: Record<string, ScheduledPromo[]> = {};
		const from = Date.parse(jakartaToISO(startsAt) ?? '');
		const to = Date.parse(jakartaToISO(endsAt) ?? '');
		for (const p of promos) {
			const field = fieldName(p);
			if (p.schedule_id === schedule?.id || !hasPrice(field)) continue;
			if (Date.parse(p.starts_at) < to && from < Date.parse(p.ends_at)) (out[field] ??= []).push(p);
		}
		return out;
	});
	const overlapCount = $derived(Object.keys(overlaps).length);
</script>

<form
	method="POST"
	action={schedule ? '?/save' : undefined}
	data-testid="schedule-form"
	{@attach enhance(() => {
		submitting = true;
		return async ({ result, update }) => {
			submitting = false;
			if (result.type === 'success') onSuccess?.();
			await update({ navigate: false, reset: false });
		};
	})}
>
	{#if errorText}
		<div class="hp-alert-red" role="alert" data-testid="schedule-form-error">
			<i class="fas fa-exclamation-triangle" style="margin-right:8px" aria-hidden="true"
			></i>{errorText}
		</div>
	{/if}

	<fieldset disabled={applied}>
		<div class="hp-formrow">
			<label for="field-name">Name<span style="color:#d9534f"> *</span></label>
			<div class="hp-field">
				<input
					id="field-name"
					name="name"
					class="hp-input"
					required
					maxlength="150"
					bind:value={name}
					data-testid="schedule-name"
				/>
				<div class="hp-help" style="margin-top:3px">Clients do not see this name.</div>
			</div>
		</div>

		<div class="hp-formrow">
			<label for="field-starts_at">Starts At (WIB)<span style="color:#d9534f"> *</span></label>
			<div class="hp-field">
				<input
					id="field-starts_at"
					name="starts_at"
					type="datetime-local"
					class="hp-input"
					required
					bind:value={startsAt}
					data-testid="schedule-starts"
				/>
			</div>
		</div>

		<div class="hp-formrow">
			<label for="field-ends_at">Ends At (WIB)</label>
			<div class="hp-field">
				<input
					id="field-ends_at"
					name="ends_at"
					type="datetime-local"
					class="hp-input"
					bind:value={endsAt}
					data-testid="schedule-ends"
				/>
				<div class="hp-help" style="margin-top:3px">
					The normal prices return at this time. Leave blank for a permanent change: the new prices
					then replace the normal ones.
				</div>
			</div>
		</div>

		<div class="hp-formrow">
			<span class="hp-formlabel">Renewals</span>
			<div class="hp-field">
				<label class="hp-checkline" style="padding:0">
					<input
						type="checkbox"
						name="apply_to_renewals"
						bind:checked={renewals}
						disabled={!endsAt}
						data-testid="schedule-renewals"
					/>
					Keep the promotional price on renewals
				</label>
				<div class="hp-help" style="margin-top:3px">
					For products bought during the promotion. Unchecked, they renew at the normal price.
					Domains always renew at their own renew price.
				</div>
			</div>
		</div>

		<h2 class="hp-h2" style="margin-top:18px">New Prices</h2>
		<p class="hp-lead">
			Fill in the prices that change and leave the rest blank. 0 makes an item free. Setup fees,
			options and custom specs keep their normal price.
		</p>

		{#if rows.length === 0}
			<div class="hp-alert-yellow" data-testid="schedule-no-targets">
				There are no prices to change yet. Add one under
				<a style="text-decoration:underline" href="/admin/products">Products/Services</a> or
				<a style="text-decoration:underline" href="/admin/domains/pricing">Domain Pricing</a>.
			</div>
		{:else}
			<div class="hp-listbar">
				<div class="hp-count" data-testid="schedule-changed">
					{changed} of {rows.length} prices change
				</div>
				<div>
					<label class="sr-only" for="schedule-filter">Filter products and extensions</label>
					<input
						id="schedule-filter"
						type="search"
						class="hp-input"
						placeholder="Name or .com"
						bind:value={filter}
						data-testid="schedule-filter"
					/>
				</div>
			</div>
			<div role="status">
				{#if overlapCount > 0}
					<div class="hp-alert-yellow" data-testid="schedule-overlap">
						{overlapCount === 1 ? '1 price is' : `${overlapCount} prices are`} also in another promotion
						at the same time. Clients get the price of the promotion that starts last.
					</div>
				{/if}
			</div>
			<div class="hp-scroll">
				<table class="hp-table schedule-prices">
					<thead>
						<tr>
							<th>Product / Extension</th>
							<th class="r">Normal Price</th>
							<th class="r">New Price (Rp)</th>
						</tr>
					</thead>
					<tbody>
						{#each rows as row (row.field)}
							<tr class="hp-row" hidden={!matches(row)}>
								<td>
									{row.label}
									{#if row.note}<span style="color:#666">({row.note})</span>{/if}
									<div style="color:#666;font-size:12px">{row.term}</div>
									{#each overlaps[row.field] ?? [] as promo (promo.schedule_id)}
										<div class="overlap">
											Also in "{promo.name}",
											<DateText value={promo.starts_at} mode="datetime" /> to
											<DateText value={promo.ends_at} mode="datetime" />
										</div>
									{/each}
								</td>
								<td class="r"><MoneyText amount={row.price} /></td>
								<td class="r">
									<input
										type="number"
										min="0"
										step="1"
										class="hp-input"
										style="width:100%;min-width:92px;max-width:150px;text-align:right"
										name={row.field}
										aria-label={`New price for ${row.label}, ${row.term}`}
										bind:value={prices[row.field]}
										data-testid={`schedule-${row.field}`}
									/>
								</td>
							</tr>
						{/each}
						{#if shown === 0}
							<tr>
								<td colspan="3" style="text-align:center;padding:28px;color:#666">
									Nothing matches "{filter}".
								</td>
							</tr>
						{/if}
					</tbody>
				</table>
			</div>
		{/if}
	</fieldset>

	<div class="hp-form-actions">
		<a href="/admin/price-schedules" class="hp-btn">{applied ? 'Back' : 'Cancel'}</a>
		{#if !applied}
			<!-- The browser cannot point at an invalid field in a hidden row. -->
			<button
				type="submit"
				class="hp-btn hp-btn-primary"
				disabled={submitting}
				aria-busy={submitting}
				onclick={() => (filter = '')}
				data-testid="schedule-submit"
			>
				{submitting ? 'Saving…' : submitLabel}
			</button>
		{/if}
	</div>
</form>

<style>
	fieldset {
		border: 0;
		margin: 0;
		padding: 0;
		min-width: 0;
	}
	.overlap {
		margin-top: 2px;
		font-size: 12px;
		color: #8a5a00;
	}
	/* Three short columns fit a phone, so the price fields need no scrolling. */
	.schedule-prices {
		min-width: 0 !important;
	}
</style>
