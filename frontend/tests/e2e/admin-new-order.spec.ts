import { expect, test, type APIRequestContext, type Page } from './fixtures';
import {
	API_BASE,
	adminFindClientId,
	adminToken,
	authHeaders,
	clickBtn,
	ensureSellableTld,
	newApi,
	payInvoiceViaMock,
	pollListStatus,
	registerVerifyLogin,
	setSessionCookies,
	unique,
	uniqueDomainLabel,
	waitForMailMatch,
	type Client
} from './helpers';

/**
 * Tax per product, and orders an admin places for a client with their own
 * price or without tax. The global rate is 11% for the whole file; afterAll
 * restores the billing settings.
 */
test.describe('product tax rate and admin orders', () => {
	let api: APIRequestContext;
	let admin: string;
	let client: Client;
	let clientId: number;
	let productId: number;
	let productSlug: string;
	let tld: string;
	let tldId: number | null;
	let billing: Record<string, unknown>;

	const rp = (text: string) => Number(text.replace(/[^\d]/g, ''));
	const amount = async (page: Page, testid: string) =>
		rp(await page.getByTestId(testid).innerText());

	async function send<T>(method: 'get' | 'post' | 'put' | 'delete', path: string, data?: unknown) {
		const res = await api[method](`${API_BASE}/api/v1${path}`, {
			headers: authHeaders(admin),
			...(data ? { data } : {})
		});
		expect(res.ok(), `${method} ${path}: ${await res.text()}`).toBeTruthy();
		return (res.status() === 204 ? undefined : (await res.json()).data) as T;
	}

	const invoice = async (id: number) =>
		(await send<{ invoice: Record<string, unknown> }>('get', `/admin/invoices/${id}`)).invoice;

	/** The invoice the client is billed when this service or domain renews. */
	async function renewalInvoice(ids: { service_ids?: number[]; domain_ids?: number[] }) {
		const res = await send<{ created: { invoice_id: number }[] }>(
			'post',
			'/admin/invoices/generate-selected',
			ids
		);
		expect(res.created).toHaveLength(1);
		return invoice(res.created[0].invoice_id);
	}

	test.beforeAll(async () => {
		test.setTimeout(120_000);
		api = await newApi();
		admin = await adminToken(api);
		client = await registerVerifyLogin(api, 'neworder');
		clientId = await adminFindClientId(api, admin, client.email);

		const current = (await send<{ billing: Record<string, unknown> }>('get', '/admin/settings'))
			.billing;
		billing = Object.fromEntries(
			['tax_enabled', 'tax_rate', 'tax_inclusive'].map((k) => [`billing.${k}`, current[k]])
		);
		await send('put', '/admin/settings', {
			'billing.tax_enabled': true,
			'billing.tax_rate': 11,
			'billing.tax_inclusive': false
		});

		const groups = await send<{ id: number }[]>('get', '/admin/product-groups');
		productSlug = unique('taxed');
		productId = (
			await send<{ id: number }>('post', '/admin/products', {
				group_id: groups[0].id,
				name: `Tax ${productSlug}`,
				slug: productSlug,
				type: 'other'
			})
		).id;
		await send('put', `/admin/products/${productId}/pricing`, {
			cycle: 'monthly',
			price: 100_000,
			setup_fee: 20_000
		});
		tld = uniqueDomainLabel();
		tldId = await ensureSellableTld(api, admin, tld); // Rp150.000 a year
	});

	test.afterAll(async () => {
		await send('put', '/admin/settings', billing);
		await send('delete', `/admin/products/${productId}`);
		await send('delete', `/admin/tld-pricing/${tldId}`);
		await api.dispose();
	});

	async function setProductTax(page: Page, value: string) {
		await page.goto(`/admin/products/${productId}`);
		await page.getByRole('tab', { name: 'Pricing' }).click();
		await page.locator('#field-tax_rate').fill(value);
		await clickBtn(page, 'product-form-submit');
	}

	test('a product has its own tax rate, from the form to the renewal', async ({
		page,
		context
	}) => {
		test.setTimeout(120_000);
		await setSessionCookies(context, admin);
		await setProductTax(page, '101');
		await expect(page.getByTestId('product-form-error')).toContainText('0 to 100');
		await expect(page.locator('#field-tax_rate')).toBeVisible();
		await setProductTax(page, '5,5');
		await expect(async () => {
			await page.goto(`/admin/products/${productId}`);
			await expect(page.locator('#field-tax_rate')).toHaveValue('5.5', { timeout: 2_000 });
		}).toPass({ timeout: 15_000 });

		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await page.goto(`/order/product/${productSlug}`);
		await page.getByTestId('add-to-cart').click();
		await expect(page).toHaveURL(/\/order\/cart/);
		expect(await amount(page, 'cart-subtotal')).toBe(120_000);
		expect(await amount(page, 'cart-tax')).toBe(6_600);
		await page.getByTestId('checkout-submit').click();
		await expect(page).toHaveURL(/\/billing\/invoices\/\d+$/, { timeout: 20_000 });
		expect(await amount(page, 'invoice-tax')).toBe(6_600);
		expect(await amount(page, 'invoice-total')).toBe(126_600);

		await payInvoiceViaMock(api, client.accessToken, Number(page.url().split('/').pop()));
		const svc = await pollListStatus(
			api,
			client.accessToken,
			'/api/v1/services',
			(r) => r.product_id === productId
		);
		expect(await renewalInvoice({ service_ids: [svc.id as number] })).toMatchObject({
			subtotal: 100_000,
			tax_rate: 5.5,
			tax_total: 5_500
		});

		// One service can leave its product's rate.
		await setSessionCookies(context, admin);
		await page.goto(`/admin/services/${svc.id}`);
		const field = page.getByTestId('service-field-tax_rate');
		await expect(field).toHaveValue('');
		await field.fill('abc');
		await clickBtn(page, 'service-update-submit');
		await expect(page.getByTestId('service-action-error')).toContainText('0 to 100');
		await field.fill('0');
		await clickBtn(page, 'service-update-submit');
		await expect(async () => {
			await page.goto(`/admin/services/${svc.id}`);
			await expect(field).toHaveValue('0', { timeout: 2_000 });
		}).toPass({ timeout: 15_000 });

		await setProductTax(page, '');
		await expect(async () => {
			await page.goto(`/admin/products/${productId}`);
			await expect(page.locator('#field-tax_rate')).toHaveValue('', { timeout: 2_000 });
		}).toPass({ timeout: 15_000 });
	});

	for (const applyToRenewals of [false, true]) {
		test(`admin orders for a client at special prices without tax, ${
			applyToRenewals ? 'renewals included' : 'first invoice only'
		}`, async ({ page, context }) => {
			test.setTimeout(150_000);
			const hosting = `${uniqueDomainLabel()}.example.test`;
			const domain = `${uniqueDomainLabel()}.${tld}`;
			await setSessionCookies(context, admin);
			await page.goto('/admin/orders');
			await page.getByTestId('order-add-new').click();
			await expect(page).toHaveURL(/\/admin\/orders\/new$/);

			await page.getByTestId('order-create-client-search').fill(client.email);
			await page.getByTestId('order-create-client-search-submit').click();
			await expect(page).toHaveURL(/client_search=/);
			await page.getByTestId('order-create-client').selectOption(String(clientId));
			await page.getByTestId('order-item-product-0').selectOption(String(productId));
			await page.getByTestId('order-item-domain-0').fill(hosting);
			await page.getByTestId('order-item-price-0').fill('30000');
			await page.getByTestId('order-add-item').click();
			await page.getByTestId('order-item-type-1').selectOption('domain_register');
			await page.getByTestId('order-item-domain-1').fill(domain);
			await page.getByTestId('order-item-years-1').fill('2');
			await page.getByTestId('order-item-price-1').fill('100000');
			if (applyToRenewals) await page.getByTestId('order-apply-to-renewals').check();

			// Taxed at the global rate until the order is made exempt.
			await page.getByTestId('order-create-quote').click();
			await expect(page.getByTestId('order-quote-item-0')).toContainText('120.000');
			await expect(page.getByTestId('order-quote-item-0')).toContainText('11%');
			expect(await amount(page, 'order-quote-tax')).toBe(14_300);
			expect(await amount(page, 'order-quote-total')).toBe(144_300);
			await page.getByTestId('order-tax-exempt').check();
			await expect(page.getByTestId('order-quote')).toHaveCount(0);
			await page.getByTestId('order-create-quote').click();
			expect(await amount(page, 'order-quote-total')).toBe(130_000);
			const renewal = applyToRenewals ? ['30.000', '50.000'] : ['100.000', '150.000'];
			for (const [i, price] of renewal.entries()) {
				await expect(page.getByTestId(`order-quote-item-${i}`).locator('td').last()).toContainText(
					price
				);
			}

			await page.setViewportSize({ width: 375, height: 800 });
			expect(
				await page.evaluate(() => document.documentElement.scrollWidth),
				'no sideways scroll on a phone'
			).toBeLessThanOrEqual(375);

			await page.getByTestId('order-create-notes').fill('Agreed by phone');
			await page.getByTestId('order-create-submit').click();
			await expect(page).toHaveURL(/\/admin\/orders\/\d+$/, { timeout: 20_000 });
			await expect(page.getByTestId('order-status')).toHaveText('pending');

			// The client got the invoice by email, at the special price.
			const href = await page.getByTestId('order-invoice-link').getAttribute('href');
			const invoiceId = Number(href?.split('/').pop());
			const billed = await invoice(invoiceId);
			expect(billed).toMatchObject({ subtotal: 130_000, tax_total: 0, total: 130_000 });
			await waitForMailMatch(api, client.email, new RegExp(`(${billed.invoice_number})`));

			await payInvoiceViaMock(api, client.accessToken, invoiceId);
			const find = (path: string, key: string, value: string) =>
				pollListStatus(api, client.accessToken, path, (r) => r[key] === value);
			const svc = await find('/api/v1/services', 'domain', hosting);
			const dom = await find('/api/v1/domains', 'name', domain);
			expect(await renewalInvoice({ service_ids: [svc.id as number] })).toMatchObject(
				applyToRenewals
					? { subtotal: 30_000, tax_total: 0 }
					: { subtotal: 100_000, tax_total: 11_000 }
			);
			expect(await renewalInvoice({ domain_ids: [dom.id as number] })).toMatchObject(
				applyToRenewals
					? { subtotal: 50_000, tax_total: 0 }
					: { subtotal: 150_000, tax_total: 16_500 }
			);

			// The exemption is visible on the domain, and can be ended there.
			await page.goto(`/admin/domains/${dom.id}`);
			const field = page.getByTestId('domain-settings-tax-rate');
			await expect(field).toHaveValue(applyToRenewals ? '0' : '');
			await field.fill('200');
			const save = page.getByTestId('domain-settings-form').locator('button[type="submit"]');
			await save.click();
			await expect(page.getByText('Tax rate must be a number from 0 to 100').first()).toBeVisible();
			await field.fill(applyToRenewals ? '' : '7.5');
			await save.click();
			await expect(async () => {
				await page.goto(`/admin/domains/${dom.id}`);
				await expect(field).toHaveValue(applyToRenewals ? '' : '7.5', { timeout: 2_000 });
			}).toPass({ timeout: 15_000 });
		});
	}

	test('a refused order says why and keeps the form', async ({ page, context }) => {
		await setSessionCookies(context, admin);
		await page.goto(`/admin/orders/new?client_search=${encodeURIComponent(client.email)}`);
		await page.getByTestId('order-create-client').selectOption(String(clientId));
		await page.getByTestId('order-item-product-0').selectOption(String(productId));
		await page.getByTestId('order-item-cycle-0').selectOption('annually');
		await page.getByTestId('order-add-item').click();
		await page.getByTestId('order-item-type-1').selectOption('domain_register');
		await page.getByTestId('order-item-domain-1').fill('toko.not-sold-here');
		for (const button of ['order-create-quote', 'order-create-submit']) {
			await page.getByTestId(button).click();
			const error = page.getByTestId('order-create-error');
			await expect(error).toContainText('Item 1 cycle');
			await expect(error).toContainText('Item 2 domain');
			await expect(page).toHaveURL(/\/admin\/orders\/new/);
		}
		await page.getByTestId('order-item-remove-1').click();
		await expect(page.getByTestId('order-item-1')).toHaveCount(0);
		await expect(page.getByTestId('order-item-cycle-0')).toHaveValue('annually');
	});
});
