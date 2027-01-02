<script lang="ts">
	import { appName } from '$lib/appName';
	import { enhance } from '$app/forms';
	import MoneyText from '$lib/components/MoneyText.svelte';
	import type { PageProps } from './$types';
	import { clientDisplayName } from '../../invoices/types';

	let { data, form }: PageProps = $props();

	const TYPES = [
		{ value: 'product', label: 'Product/Service' },
		{ value: 'domain_register', label: 'Domain Registration' },
		{ value: 'domain_transfer', label: 'Domain Transfer' }
	];
	const CYCLES = [
		{ value: 'one_time', label: 'One Time' },
		{ value: 'monthly', label: 'Monthly' },
		{ value: 'quarterly', label: 'Quarterly' },
		{ value: 'semiannually', label: 'Semi-Annually' },
		{ value: 'annually', label: 'Annually' },
		{ value: 'biennially', label: 'Biennially' }
	];

	let nextKey = 0;
	function newItem() {
		return {
			key: nextKey++,
			type: 'product',
			productId: '',
			cycle: 'monthly',
			domain: '',
			years: 1,
			eppCode: '',
			priceOverride: null as number | null
		};
	}

	let clientId = $state('');
	let items = $state([newItem()]);
	let taxExempt = $state(false);
	let applyToRenewals = $state(false);
	let notes = $state('');
	let pending = $state<'quote' | 'create' | null>(null);

	const isProduct = (type: string) => type === 'product';
	const isConfigurable = (id: string) =>
		data.products.some((p) => String(p.id) === id && p.configurable);

	const orderJson = $derived(
		JSON.stringify({
			client_id: Number(clientId) || 0,
			items: items.map((it) => ({
				item_type: it.type,
				domain: it.domain.trim().toLowerCase(),
				price_override: it.priceOverride,
				...(isProduct(it.type)
					? { product_id: Number(it.productId) || 0, cycle: it.cycle }
					: { domain_years: it.years }),
				...(it.type === 'domain_transfer' && { epp_code: it.eppCode.trim() })
			})),
			tax_exempt: taxExempt,
			apply_to_renewals: applyToRenewals
		})
	);
	// A quote for an order that has been edited since would show wrong totals.
	const quote = $derived(form?.quote && form.quotedFor === orderJson ? form.quote : null);
</script>

<svelte:head>
	<title>Add New Order | {appName()} Admin</title>
</svelte:head>

<h1 class="hp-h1">Add New Order</h1>
<p class="hp-lead">Place an order for a client, with your own prices or without tax if needed.</p>

{#if data.loadError}
	<div class="hp-alert-yellow" role="alert">{data.loadError}</div>
{/if}

<div class="hp-panel" style="padding:16px 20px;max-width:960px">
	<!-- Separate GET form: forms must not nest. -->
	<form method="GET" action="/admin/orders/new" class="client-search">
		<label for="client_search" class="hp-field-label">Find a client</label>
		<div style="display:flex;gap:8px">
			<input
				id="client_search"
				type="search"
				name="client_search"
				value={data.clientSearch}
				placeholder="Name, email or company"
				data-testid="order-create-client-search"
				class="hp-input"
				style="flex:1 1 auto;min-width:0"
			/>
			<button type="submit" data-testid="order-create-client-search-submit" class="hp-btn">
				<i class="fas fa-search" aria-hidden="true"></i>Search
			</button>
		</div>
	</form>

	<form
		method="POST"
		action="?/quote"
		data-testid="order-create-form"
		{@attach enhance(({ action }) => {
			pending = action.search === '?/create' ? 'create' : 'quote';
			return async ({ update }) => {
				pending = null;
				await update({ reset: false, navigate: false });
			};
		})}
	>
		<label for="client_id" class="hp-field-label">Client *</label>
		<select
			id="client_id"
			bind:value={clientId}
			class="hp-select"
			data-testid="order-create-client"
			required
		>
			<option value="" disabled>Choose a client…</option>
			{#each data.clients as c (c.id)}
				<option value={String(c.id)}>
					{clientDisplayName(c)}{c.email ? ` (${c.email})` : ''}
				</option>
			{/each}
		</select>
		{#if data.clients.length === 0}
			<div class="hp-help" style="margin-top:3px">No matching clients. Try another search.</div>
		{/if}

		{#each items as item, i (item.key)}
			<fieldset class="item" data-testid={`order-item-${i}`}>
				<legend>Item {i + 1}</legend>
				<div class="grid">
					<div>
						<label for={`type-${item.key}`} class="hp-field-label">Type</label>
						<select
							id={`type-${item.key}`}
							bind:value={item.type}
							class="hp-select"
							data-testid={`order-item-type-${i}`}
						>
							{#each TYPES as t (t.value)}
								<option value={t.value}>{t.label}</option>
							{/each}
						</select>
					</div>
					{#if isProduct(item.type)}
						<div>
							<label for={`product-${item.key}`} class="hp-field-label">Product *</label>
							<select
								id={`product-${item.key}`}
								bind:value={item.productId}
								class="hp-select"
								data-testid={`order-item-product-${i}`}
								required
							>
								<option value="" disabled>Choose a product…</option>
								{#each data.products as p (p.id)}
									<option value={String(p.id)}>{p.name}{p.hidden ? ' (hidden)' : ''}</option>
								{/each}
							</select>
						</div>
						<div>
							<label for={`cycle-${item.key}`} class="hp-field-label">Billing Cycle</label>
							<select
								id={`cycle-${item.key}`}
								bind:value={item.cycle}
								class="hp-select"
								data-testid={`order-item-cycle-${i}`}
							>
								{#each CYCLES as c (c.value)}
									<option value={c.value}>{c.label}</option>
								{/each}
							</select>
						</div>
					{:else}
						<div>
							<label for={`years-${item.key}`} class="hp-field-label">Years</label>
							<input
								id={`years-${item.key}`}
								type="number"
								min="1"
								max="10"
								bind:value={item.years}
								class="hp-input"
								data-testid={`order-item-years-${i}`}
								required
							/>
						</div>
					{/if}
					<div>
						<label for={`domain-${item.key}`} class="hp-field-label">
							Domain{isProduct(item.type) ? '' : ' *'}
						</label>
						<input
							id={`domain-${item.key}`}
							bind:value={item.domain}
							placeholder="example.com"
							autocapitalize="none"
							class="hp-input"
							data-testid={`order-item-domain-${i}`}
							required={!isProduct(item.type)}
						/>
					</div>
					{#if item.type === 'domain_transfer'}
						<div>
							<label for={`epp-${item.key}`} class="hp-field-label">EPP Code *</label>
							<input
								id={`epp-${item.key}`}
								bind:value={item.eppCode}
								autocomplete="off"
								class="hp-input"
								data-testid={`order-item-epp-${i}`}
								required
							/>
						</div>
					{/if}
					<div>
						<label for={`price-${item.key}`} class="hp-field-label">Price Override (Rp)</label>
						<input
							id={`price-${item.key}`}
							type="number"
							min="0"
							step="1"
							bind:value={item.priceOverride}
							placeholder="Normal price"
							aria-describedby="price-help"
							class="hp-input"
							data-testid={`order-item-price-${i}`}
						/>
					</div>
				</div>
				{#if isProduct(item.type) && isConfigurable(item.productId)}
					<div class="hp-help" style="margin-top:8px">
						This product is configurable. The order uses its default specs.
					</div>
				{/if}
				{#if items.length > 1}
					<button
						type="button"
						class="hp-btn"
						style="margin-top:10px"
						data-testid={`order-item-remove-${i}`}
						onclick={() => (items = items.filter((x) => x.key !== item.key))}
					>
						<i class="fas fa-trash" aria-hidden="true"></i>Remove Item {i + 1}
					</button>
				{/if}
			</fieldset>
		{/each}

		<p id="price-help" class="hp-help" style="margin:8px 0 12px">
			Price Override is the price of the whole item before tax, setup fee and all years included.
			Leave blank to charge the normal price. 0 makes it free.
		</p>
		<button
			type="button"
			class="hp-btn"
			data-testid="order-add-item"
			disabled={items.length >= 20}
			onclick={() => (items = [...items, newItem()])}
		>
			<i class="fas fa-plus" aria-hidden="true"></i>Add Another Item
		</button>

		<div class="options">
			<label class="hp-checkline">
				<input type="checkbox" bind:checked={taxExempt} data-testid="order-tax-exempt" />
				Tax exempt
			</label>
			<div class="hp-help">No tax on this order, whatever the product or TLD rate is.</div>
			<label class="hp-checkline">
				<input
					type="checkbox"
					bind:checked={applyToRenewals}
					data-testid="order-apply-to-renewals"
				/>
				Apply to renewals
			</label>
			<div class="hp-help">
				Renewal invoices keep the price overrides and the tax exemption. Without it, only the first
				invoice uses them.
			</div>
		</div>

		<label for="notes" class="hp-field-label">Notes</label>
		<input
			id="notes"
			name="notes"
			maxlength="1000"
			bind:value={notes}
			class="hp-input"
			data-testid="order-create-notes"
		/>
		<input type="hidden" name="order_json" value={orderJson} />

		<div aria-live="polite">
			{#if form?.errorMessage}
				<div class="hp-alert-red" style="margin-top:14px" data-testid="order-create-error">
					<i class="fas fa-exclamation-triangle" style="margin-right:8px" aria-hidden="true"
					></i>{form.errorMessage}
				</div>
			{/if}
			{#if quote}
				<div class="hp-scroll" style="margin-top:14px">
					<table class="hp-table" data-testid="order-quote">
						<thead>
							<tr>
								<th>Item</th>
								<th class="r">Normal Price</th>
								<th class="r">This Order</th>
								<th class="r">Tax</th>
								<th class="r">Renewal (before tax)</th>
							</tr>
						</thead>
						<tbody>
							{#each quote.items as line, i (i)}
								<tr data-testid={`order-quote-item-${i}`}>
									<td>{line.description}</td>
									<td class="r"><MoneyText amount={line.normal_amount} /></td>
									<td class="r"><MoneyText amount={line.amount} /></td>
									<td class="r">{line.tax_rate ? `${line.tax_rate}%` : 'None'}</td>
									<td class="r">
										{#if line.renewal_amount === null}
											None
										{:else}
											<MoneyText amount={line.renewal_amount} />
										{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				<dl class="totals">
					<dt>Subtotal</dt>
					<dd><MoneyText amount={quote.subtotal} /></dd>
					<dt>Tax{quote.tax_inclusive ? ' (included)' : ''}</dt>
					<dd data-testid="order-quote-tax"><MoneyText amount={quote.tax_total} /></dd>
					<dt class="total">Total</dt>
					<dd class="total" data-testid="order-quote-total"><MoneyText amount={quote.total} /></dd>
				</dl>
			{/if}
		</div>

		<p class="hp-help" style="margin:16px 0 0">
			Creating the order emails the invoice to the client. If the total is Rp0, the order is
			activated right away instead.
		</p>
		<div class="hp-form-actions" style="justify-content:flex-end;flex-wrap:wrap;margin-top:12px">
			<a href="/admin/orders" class="hp-btn">Cancel</a>
			<!-- First submit button: Enter calculates, it never places the order. -->
			<button
				type="submit"
				class="hp-btn"
				disabled={pending !== null}
				aria-busy={pending === 'quote'}
				data-testid="order-create-quote"
			>
				<i class="fas fa-calculator" aria-hidden="true"></i>{pending === 'quote'
					? 'Calculating…'
					: 'Calculate Total'}
			</button>
			<button
				type="submit"
				formaction="?/create"
				class="hp-btn hp-btn-primary"
				disabled={pending !== null}
				aria-busy={pending === 'create'}
				data-testid="order-create-submit"
			>
				<i class="fas fa-check" aria-hidden="true"></i>{pending === 'create'
					? 'Creating…'
					: 'Create Order'}
			</button>
		</div>
	</form>
</div>

<style>
	.client-search {
		margin-bottom: 14px;
	}
	.item {
		margin: 16px 0 0;
		padding: 10px 14px 14px;
		border: 1px solid #ddd;
		border-radius: 4px;
		min-width: 0;
	}
	.item legend {
		padding: 0 6px;
		font-weight: 600;
		color: #555;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
		gap: 12px;
	}
	label.hp-field-label {
		display: block;
	}
	.totals {
		display: grid;
		grid-template-columns: auto auto;
		justify-content: end;
		gap: 4px 20px;
		margin: 10px 9px 0;
		text-align: right;
	}
	.totals dd {
		margin: 0;
	}
	.totals .total {
		font-weight: 700;
	}
	.options {
		margin: 14px 0;
		padding: 4px 0;
		border-top: 1px solid #eee;
	}
	.options .hp-help {
		margin: -4px 0 2px 22px;
	}
</style>
