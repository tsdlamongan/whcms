import { expect, test, type APIRequestContext, type Page } from './fixtures';
import {
	API_BASE,
	adminToken,
	authHeaders,
	clickBtn,
	createOrder,
	ensureSellableTld,
	newApi,
	payInvoiceViaMock,
	pollListStatus,
	registerVerifyLogin,
	setSessionCookies,
	unique,
	uniqueDomainLabel
} from './helpers';

/**
 * Scheduled prices (/admin/price-schedules): a promotion from the admin form to
 * the store, the cart, the invoice and the renewal price; a schedule that has
 * not started; and a permanent change that the worker applies. Every test owns
 * its product and extension.
 */

/** A `datetime-local` value (WIB) this many hours from now. */
const wib = (hours: number) =>
	new Date(Date.now() + (7 + hours) * 3_600_000).toISOString().slice(0, 16);
const iso = (hours: number) => new Date(Date.now() + hours * 3_600_000).toISOString();

test.describe('scheduled prices', () => {
	let api: APIRequestContext;
	let admin: string;
	let product: { id: number; slug: string; name: string };
	let tld: string;
	let tldId: number;
	let schedules: number[];

	async function send<T>(method: 'get' | 'post' | 'put' | 'delete', path: string, data?: unknown) {
		const res = await api[method](`${API_BASE}/api/v1${path}`, {
			headers: authHeaders(admin),
			...(data ? { data } : {})
		});
		expect(res.ok(), `${method} ${path}: ${await res.text()}`).toBeTruthy();
		return (res.status() === 204 ? undefined : (await res.json()).data) as T;
	}

	async function schedule(data: Record<string, unknown>): Promise<number> {
		const { id } = await send<{ id: number }>('post', '/admin/price-schedules', {
			name: unique('Schedule'),
			...data
		});
		schedules.push(id);
		return id;
	}

	const monthly = async () =>
		(
			await send<{ pricing: { cycle: string; price: number; regular_price?: number }[] }>(
				'get',
				`/products/${product.slug}`
			)
		).pricing[0];

	/** Sell the product at 50.000 a month and the extension at 150.000 a year. */
	test.beforeEach(async () => {
		api = await newApi();
		admin = await adminToken(api);
		schedules = [];
		const groups = await send<{ id: number }[]>('get', '/admin/product-groups');
		const slug = unique('promo');
		const name = `Promo ${slug}`;
		const { id } = await send<{ id: number }>('post', '/admin/products', {
			group_id: groups[0].id,
			name,
			slug,
			type: 'other'
		});
		product = { id, slug, name };
		await send('put', `/admin/products/${id}/pricing`, { cycle: 'monthly', price: 50_000 });
		await send('put', `/admin/products/${id}/pricing`, { cycle: 'annually', price: 500_000 });
		tld = uniqueDomainLabel();
		tldId = (await ensureSellableTld(api, admin, tld))!;
	});

	test.afterEach(async () => {
		for (const id of schedules) {
			await api.delete(`${API_BASE}/api/v1/admin/price-schedules/${id}`, {
				headers: authHeaders(admin)
			});
		}
		await send('delete', `/admin/products/${product.id}`);
		await send('delete', `/admin/tld-pricing/${tldId}`);
		await api.dispose();
	});

	async function setPrice(page: Page, filter: string, field: string, price: string) {
		await page.getByTestId('schedule-filter').fill(filter);
		await page.getByTestId(`schedule-price:${field}`).fill(price);
	}

	test('a promotion runs from the admin form to the renewal price', async ({ page, context }) => {
		test.setTimeout(180_000);
		await setSessionCookies(context, admin);
		await page.goto('/admin/price-schedules');
		await page.getByTestId('schedule-create-link').click();
		await expect(page.getByTestId('schedule-form')).toBeVisible();

		const promo = unique('Promo');
		await page.getByTestId('schedule-name').fill(promo);
		await page.getByTestId('schedule-starts').fill(wib(-1));
		await expect(page.getByTestId('schedule-renewals')).toBeDisabled();
		await page.getByTestId('schedule-ends').fill(wib(-2));
		await expect(page.getByTestId('schedule-renewals')).toBeEnabled();

		// Nothing to change, then an end before the start.
		await page.getByTestId('schedule-submit').click();
		await expect(page.getByTestId('schedule-form-error')).toContainText('at least one new price');
		await setPrice(page, product.name, `product:${product.id}:monthly`, '20000');
		await setPrice(page, `.${tld}`, `tld:${tldId}:1`, '15000');
		await expect(page.getByTestId('schedule-changed')).toContainText('2 of');
		await page.getByTestId('schedule-submit').click();
		await expect(page.getByTestId('schedule-form-error')).toContainText('after the start');

		await page.getByTestId('schedule-ends').fill(wib(24));
		await page.getByTestId('schedule-submit').click();
		await expect(page).toHaveURL(/\/admin\/price-schedules$/);
		const row = page.locator('tr', { hasText: promo });
		await expect(row).toContainText('Active');
		schedules.push(Number((await row.getAttribute('data-testid'))!.split('-').pop()));

		// Store: normal price crossed out, end time, renewal price.
		const client = await registerVerifyLogin(api, 'promo');
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await page.goto(`/order/product/${product.slug}`);
		await expect(page.getByTestId('product-cycle-annually')).toBeVisible();
		await expect(page.getByTestId('promo-note')).toContainText('Rp50.000');
		await expect(page.getByTestId('promo-note')).toContainText('Promotion ends');
		await expect(page.getByTestId('product-renews-at-monthly')).toContainText('Rp50.000');
		await expect(page.getByTestId('spec-estimate-total')).toContainText('Rp20.000');
		await clickBtn(page, 'add-to-cart');
		await expect(page).toHaveURL(/\/order\/cart$/);

		const domain = `${uniqueDomainLabel()}.${tld}`;
		await page.goto(`/order/domain?q=${domain}`);
		const result = page.getByTestId(`domain-result-${domain}`);
		await expect(result).toContainText('Rp15.000');
		await expect(result.getByTestId('promo-note')).toContainText('Rp150.000');
		// Two years have no promotion.
		await page.getByTestId(`domain-years-${domain}`).selectOption('2');
		await expect(result).toContainText('Rp300.000');
		await expect(result.getByTestId('promo-note')).toHaveCount(0);
		await page.getByTestId(`domain-years-${domain}`).selectOption('1');
		await page.getByTestId(`domain-register-${domain}`).click();
		await expect(page.getByTestId(`domain-in-cart-${domain}`)).toBeVisible();

		await page.goto('/order/cart');
		await expect(page.getByTestId('cart-item-0')).toContainText('Rp20.000');
		await expect(page.getByTestId('cart-item-1')).toContainText('Rp15.000');
		await page.getByTestId('checkout-submit').click();
		await expect(page).toHaveURL(/\/billing\/invoices\/\d+$/, { timeout: 20_000 });

		const invoiceId = Number(page.url().split('/').pop());
		const { invoice } = await send<{ invoice: { subtotal: number } }>(
			'get',
			`/admin/invoices/${invoiceId}`
		);
		expect(invoice.subtotal).toBe(35_000);
		await payInvoiceViaMock(api, client.accessToken, invoiceId);
		const service = await pollListStatus(
			api,
			client.accessToken,
			'/api/v1/services',
			(r) => r.product_id === product.id
		);
		expect(service.recurring_amount, 'renews at the normal price').toBe(50_000);
		const registered = await pollListStatus(
			api,
			client.accessToken,
			'/api/v1/domains',
			(r) => r.name === domain,
			'active',
			90_000
		);
		expect(registered.recurring_amount).toBe(150_000);

		// Deleting the promotion ends it at once.
		await setSessionCookies(context, admin);
		await page.goto('/admin/price-schedules');
		await page.getByTestId(`schedule-delete-${schedules[0]}`).click();
		const dialog = page.getByRole('dialog');
		await expect(dialog).toContainText('the normal prices return');
		await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
		await expect(page.getByTestId(`row-schedule-${schedules[0]}`)).toHaveCount(0);
		expect(await monthly()).toEqual(expect.objectContaining({ price: 50_000 }));
		expect((await monthly()).regular_price).toBeUndefined();
	});

	test('renewals keep the promotional price when the schedule says so', async ({
		page,
		context
	}) => {
		test.setTimeout(120_000);
		const id = await schedule({
			starts_at: iso(-1),
			ends_at: iso(1),
			items: [{ product_id: product.id, cycle: 'monthly', price: 20_000 }]
		});
		await setSessionCookies(context, admin);
		await page.goto(`/admin/price-schedules/${id}`);
		await expect(page.getByTestId('schedule-active-note')).toBeVisible();
		await page.getByTestId('schedule-renewals').check();
		// A free price on every renewal would never be invoiced again.
		const price = page.getByTestId(`schedule-price:product:${product.id}:monthly`);
		await price.fill('0');
		await page.getByTestId('schedule-submit').click();
		await expect(page.getByTestId('schedule-form-error')).toContainText('never be invoiced again');
		await price.fill('20000');
		await page.getByTestId('schedule-submit').click();
		await expect(page.getByText('Schedule saved.')).toBeVisible();
		await page.reload();
		await expect(page.getByTestId('schedule-renewals')).toBeChecked();

		const client = await registerVerifyLogin(api, 'promorenew');
		const invoiceId = await createOrder(api, client.accessToken, [
			{ item_type: 'product', product_id: product.id, cycle: 'monthly' }
		]);
		await payInvoiceViaMock(api, client.accessToken, invoiceId);
		const service = await pollListStatus(
			api,
			client.accessToken,
			'/api/v1/services',
			(r) => r.product_id === product.id
		);
		expect(service.recurring_amount).toBe(20_000);
	});

	test('staff see overlapping and running promotions while they set prices', async ({
		page,
		context
	}) => {
		const running = await schedule({
			name: 'Promo Berjalan',
			starts_at: iso(-1),
			ends_at: iso(5),
			items: [
				{ product_id: product.id, cycle: 'monthly', price: 20_000 },
				{ tld_pricing_id: tldId, years: 1, price: 15_000 }
			]
		});
		await setSessionCookies(context, admin);

		await page.goto('/admin/price-schedules/new');
		await page.getByTestId('schedule-starts').fill(wib(2));
		await page.getByTestId('schedule-ends').fill(wib(8));
		await setPrice(page, product.name, `product:${product.id}:monthly`, '30000');
		await expect(page.getByTestId('schedule-overlap')).toContainText('1 price is also');
		await expect(page.getByText('Also in "Promo Berjalan"')).toBeVisible();
		await page.getByTestId('schedule-starts').fill(wib(6));
		await expect(page.getByTestId('schedule-overlap')).toHaveCount(0);

		// A schedule does not overlap with itself.
		await page.goto(`/admin/price-schedules/${running}`);
		await expect(page.getByTestId('schedule-changed')).toContainText('2 of');
		await expect(page.getByTestId('schedule-overlap')).toHaveCount(0);

		await page.goto(`/admin/products/${product.id}`);
		await page.getByRole('tab', { name: 'Pricing' }).click();
		await expect(page.getByTestId('product-promo-note')).toContainText('Monthly: Rp20.000');
		await page.goto('/admin/domains/pricing');
		await expect(page.getByTestId(`tld-promo-${tldId}-1`)).toContainText('Rp15.000,- for 1 year');
	});

	test('a permanent change waits for its start, then becomes the normal price', async ({
		page,
		context
	}) => {
		test.setTimeout(150_000);
		const items = [
			{ product_id: product.id, cycle: 'monthly', price: 75_000 },
			{ tld_pricing_id: tldId, years: 1, price: 175_000 }
		];
		await schedule({ starts_at: iso(1), items: items.map((i) => ({ ...i, price: 99_000 })) });
		const due = await schedule({ starts_at: iso(-1), items });

		await expect
			.poll(async () => (await monthly()).price, {
				timeout: 100_000,
				message: 'waiting for the worker to apply the new price'
			})
			.toBe(75_000);
		expect((await monthly()).regular_price).toBeUndefined();
		const row = await send<{ register_prices: Record<string, number> }>(
			'get',
			`/admin/tld-pricing/${tldId}`
		);
		expect(row.register_prices['1']).toBe(175_000);
		expect(row.register_prices['2']).toBe(300_000);

		await setSessionCookies(context, admin);
		await page.goto(`/admin/price-schedules/${due}`);
		await expect(page.getByTestId('schedule-status')).toHaveText('Applied');
		await expect(page.getByTestId('schedule-applied-note')).toBeVisible();
		await expect(page.getByTestId('schedule-name')).toBeDisabled();
		await expect(page.getByTestId('schedule-submit')).toHaveCount(0);
	});

	test('the cart goes back to the normal price when the promotion is over', async ({ page }) => {
		await page.addInitScript((item) => {
			localStorage.setItem('whcms.cart.v1', JSON.stringify({ items: [item], coupon: null }));
		}, {
			uid: 'x',
			item_type: 'product',
			product_id: product.id,
			product_name: product.name,
			cycle: 'monthly',
			unit_price: 20_000,
			regular_unit_price: 50_000,
			promo_ends_at: iso(-1),
			setup_fee: 0
		});
		await page.goto('/order/cart');
		await expect(page.getByTestId('cart-item-0')).toContainText('Rp50.000');
		await expect(page.getByTestId('cart-item-0')).not.toContainText('Rp20.000');
		await expect(page.getByTestId('promo-note')).toHaveCount(0);
	});
});
