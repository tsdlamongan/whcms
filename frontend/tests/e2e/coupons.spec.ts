import { expect, test, type APIRequestContext, type Page } from './fixtures';
import {
	API_BASE,
	CAPTCHA_TOKEN,
	adminToken,
	authHeaders,
	clickBtn,
	newApi,
	payInvoiceViaMock,
	pollListStatus,
	registerVerifyLogin,
	setSessionCookies,
	unique,
	type Client
} from './helpers';

/**
 * Coupons from the admin form to the invoice: a coupon limited to products, the
 * discount in the cart and on the invoice, renewals with a recurring coupon, and
 * the credit for changing plan in a discounted first term.
 */

interface Product {
	id: number;
	name: string;
}

test.describe('coupons', () => {
	let api: APIRequestContext;
	let admin: string;
	let covered: Product;
	let other: Product;
	let client: Client;

	async function send<T>(
		method: 'get' | 'post' | 'put' | 'delete',
		path: string,
		data?: unknown,
		token = admin
	) {
		const res = await api[method](`${API_BASE}/api/v1${path}`, {
			headers: authHeaders(token),
			...(data ? { data } : {})
		});
		expect(res.ok(), `${method} ${path}: ${await res.text()}`).toBeTruthy();
		return (res.status() === 204 ? undefined : (await res.json()).data) as T;
	}

	async function createProduct(price: number): Promise<Product> {
		const groups = await send<{ id: number }[]>('get', '/admin/product-groups');
		const slug = unique('coupon');
		const product = { name: `Coupon ${slug}`, slug, type: 'other', group_id: groups[0].id };
		const { id } = await send<{ id: number }>('post', '/admin/products', product);
		await send('put', `/admin/products/${id}/pricing`, { cycle: 'monthly', price });
		return { id, name: product.name };
	}

	const newCode = () => unique('CPN').toUpperCase().replace(/[^A-Z0-9]/g, '');
	const invoiceOf = async (id: number) =>
		(await send<{ invoice: { subtotal: number; discount: number } }>('get', `/admin/invoices/${id}`))
			.invoice;
	const serviceOf = (product: Product) =>
		pollListStatus(
			api,
			client.accessToken,
			'/api/v1/services',
			(r) => r.product_id === product.id
		);

	test.beforeAll(async () => {
		test.setTimeout(90_000);
		api = await newApi();
		admin = await adminToken(api);
		covered = await createProduct(100_000);
		other = await createProduct(50_000);
		client = await registerVerifyLogin(api, 'coupon');
	});

	test.afterAll(async () => {
		for (const p of [covered, other]) await send('delete', `/admin/products/${p.id}`);
		await api.dispose();
	});

	/** Open the cart holding one month of each product, at its normal price. The
	 *  items are stored from a page outside the store: every store page counts
	 *  against the catalog rate limit that all browser specs share. */
	async function openCart(page: Page, products: { product: Product; price: number }[]) {
		if (page.url() === 'about:blank') await page.goto('/dashboard');
		await page.evaluate(
			(items) =>
				localStorage.setItem('whcms.cart.v1', JSON.stringify({ items, coupon: null })),
			products.map(({ product, price }) => ({
				uid: String(product.id),
				item_type: 'product',
				product_id: product.id,
				product_name: product.name,
				cycle: 'monthly',
				unit_price: price,
				setup_fee: 0
			}))
		);
		await page.goto('/order/cart');
	}

	async function applyCoupon(page: Page, code: string) {
		await page.getByTestId('coupon-input').fill(code);
		await page.getByTestId('coupon-apply').click();
	}

	async function checkout(page: Page): Promise<number> {
		await page.getByTestId('checkout-submit').click();
		await expect(page).toHaveURL(/\/billing\/invoices\/\d+$/, { timeout: 20_000 });
		return Number(page.url().split('/').pop());
	}

	test('a recurring coupon limited to one product, from the admin form to the renewal', async ({
		page,
		context
	}) => {
		test.setTimeout(120_000);
		const code = newCode();
		await setSessionCookies(context, admin);
		await page.goto('/admin/coupons');
		await clickBtn(page, 'coupon-create-button');
		const form = page.getByTestId('coupon-form');
		await form.locator('[name="code"]').fill(code);
		await form.locator('[name="value"]').fill('10');
		await form.locator('[name="applies_to"]').selectOption(String(covered.id));
		await form.locator('[name="recurring"]').check();
		await form.locator('[name="expires_at"]').fill('2099-12-31');
		await clickBtn(page, 'coupon-form-submit');
		const row = page.locator('tr', { hasText: code });
		await expect(row).toContainText('1 product');
		await expect(row).toContainText('31/12/2099');

		// Editing keeps the product and can take the expiry date off again.
		await row.getByRole('button', { name: 'Edit' }).click();
		await expect(form.locator('[name="applies_to"]')).toHaveValues([String(covered.id)]);
		await form.locator('[name="expires_at"]').fill('');
		await clickBtn(page, 'coupon-form-submit');
		await expect(row).toContainText('Never');
		await expect(row).toContainText('1 product');

		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await openCart(page, [{ product: other, price: 50_000 }]);
		await applyCoupon(page, code);
		await expect(page.getByTestId('coupon-error')).toBeVisible();

		await openCart(page, [
			{ product: covered, price: 100_000 },
			{ product: other, price: 50_000 }
		]);
		await applyCoupon(page, code);
		await expect(page.getByTestId('cart-discount')).toContainText('Rp10.000');
		const invoiceId = await checkout(page);
		expect(await invoiceOf(invoiceId)).toEqual(
			expect.objectContaining({ subtotal: 150_000, discount: 10_000 })
		);

		await payInvoiceViaMock(api, client.accessToken, invoiceId);
		const service = await serviceOf(covered);
		expect(service.recurring_amount).toBe(90_000);
		expect((await serviceOf(other)).recurring_amount).toBe(50_000);

		// The discount comes off once per renewal, not a second time.
		const { created } = await send<{ created: { invoice_id: number }[] }>(
			'post',
			'/admin/invoices/generate-selected',
			{ service_ids: [service.id] }
		);
		const renewal = await invoiceOf(created[0].invoice_id);
		expect(renewal.subtotal - renewal.discount).toBe(90_000);
	});

	test('a coupon may not make every renewal free', async ({ page, context }) => {
		await setSessionCookies(context, admin);
		await page.goto('/admin/coupons');
		await clickBtn(page, 'coupon-create-button');
		const form = page.getByTestId('coupon-form');
		await form.locator('[name="code"]').fill(newCode());
		await form.locator('[name="value"]').fill('100');
		await form.locator('[name="recurring"]').check();
		await clickBtn(page, 'coupon-form-submit');
		await expect(page.getByTestId('coupon-form-error')).toContainText('never be invoiced again');

		// A fixed amount can only be judged against the product it is used on.
		const code = newCode();
		await send('post', '/admin/coupons', { code, type: 'fixed', value: 50_000, recurring: true });
		const res = await api.post(`${API_BASE}/api/v1/orders`, {
			headers: authHeaders(client.accessToken),
			data: {
				items: [{ item_type: 'product', product_id: other.id, cycle: 'monthly' }],
				coupon_code: code,
				captcha_token: CAPTCHA_TOKEN
			}
		});
		expect(res.status()).toBe(422);
		expect(await res.text()).toContain('renewals free');
	});

	test('changing plan credits only what a one-time coupon left to pay', async ({
		page,
		context
	}) => {
		test.setTimeout(120_000);
		const plan = await createProduct(200_000);
		const code = newCode();
		await send('post', '/admin/coupons', { code, type: 'percentage', value: 50 });
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await openCart(page, [{ product: plan, price: 200_000 }]);
		await applyCoupon(page, code);
		await expect(page.getByTestId('coupon-applied')).toBeVisible();
		const invoiceId = await checkout(page);
		expect((await invoiceOf(invoiceId)).discount).toBe(100_000);
		await payInvoiceViaMock(api, client.accessToken, invoiceId);
		const service = await serviceOf(plan);
		expect(service.recurring_amount, 'renews at the normal price').toBe(200_000);

		// 100.000 was paid for the month; the new plan costs 50.000.
		const res = await send<{ applied: boolean; credit_issued: number }>(
			'post',
			`/services/${service.id}/upgrade`,
			{ product_id: other.id, cycle: 'monthly' },
			client.accessToken
		);
		expect(res).toEqual(expect.objectContaining({ applied: true, credit_issued: 50_000 }));
		await send('delete', `/admin/products/${plan.id}`);
	});
});
