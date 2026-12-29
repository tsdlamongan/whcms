import { expect, test, type APIRequestContext } from './fixtures';
import {
	adminToken,
	API_BASE,
	authHeaders,
	CAPTCHA_TOKEN,
	createOrder,
	newApi,
	payInvoiceViaMock,
	pollListStatus,
	registerVerifyLogin,
	setSessionCookies,
	uniqueDomainLabel,
	waitForMailMatch,
	type Client
} from './helpers';

/**
 * Domains that the registrar does not accept at the first try:
 *
 * - the storefront refuses a transfer that cannot work (no EPP code, or a name
 *   nobody has registered) before the client pays for it;
 * - a paid transfer that fails emails the client once, and an admin starts it
 *   again from the domain page with a new EPP code, or cancels and refunds it.
 *
 * The RDash mock reports names containing "taken" as registered, refuses the
 * auth code "WRONG", and refuses phone numbers with separators.
 */

const FAILED_MAIL = /(belum berhasil di registrar|at the registrar yet)/;

const takenName = () => `taken${uniqueDomainLabel()}.e2e.test`;

/** Order and pay a transfer that the registrar refuses; returns the domain id. */
async function failedTransfer(api: APIRequestContext, client: Client, domain: string) {
	const invoiceId = await createOrder(api, client.accessToken, [
		{ item_type: 'domain_transfer', domain, domain_years: 1, epp_code: 'WRONG' }
	]);
	await payInvoiceViaMock(api, client.accessToken, invoiceId);
	await waitForMailMatch(api, client.email, FAILED_MAIL);
	const row = await pollListStatus(
		api,
		client.accessToken,
		'/api/v1/domains',
		(r) => r.name === domain,
		'pending_transfer'
	);
	return row.id as number;
}

test.describe('domain registration: refused up front, retried by an admin', () => {
	let api: APIRequestContext;
	let client: Client;

	test.beforeAll(async () => {
		api = await newApi();
		client = await registerVerifyLogin(api, 'domretry');
		// Every transfer below also proves that this number reaches the registrar.
		const res = await api.patch(`${API_BASE}/api/v1/account/profile`, {
			headers: authHeaders(client.accessToken),
			data: { phone: '+62 812-0000 0000' }
		});
		expect(res.ok(), `update phone: ${await res.text()}`).toBeTruthy();
	});
	test.afterAll(async () => {
		await api.dispose();
	});

	test('a search result asks for the EPP code before the transfer goes into the cart', async ({
		page
	}) => {
		const name = takenName();
		await page.goto(`/order/domain?q=${name}`);
		await page.getByTestId(`domain-transfer-${name}`).click();
		await expect(page.getByTestId('transfer-own-domain-input')).toHaveValue(name);
		await expect(page.getByTestId('transfer-own-epp-input')).toBeFocused();

		await page.getByTestId('transfer-own-add').click();
		await expect(page.getByTestId('transfer-own-error')).toBeVisible();
		await expect(page.getByTestId(`domain-in-cart-${name}`)).toHaveCount(0);

		await page.getByTestId('transfer-own-epp-input').fill('EPP-123');
		await page.getByTestId('transfer-own-add').click();
		await expect(page.getByTestId(`domain-in-cart-${name}`)).toBeVisible();

		await page.goto('/order/cart');
		await expect(page.getByTestId('cart-items')).toContainText(name);
		await expect(page.getByTestId('cart-epp-missing-0')).toHaveCount(0);
	});

	test('a name that is still free cannot be transferred', async ({ page, context }) => {
		const name = `${uniqueDomainLabel()}.e2e.test`;
		await setSessionCookies(context, client.accessToken, client.refreshToken);

		// Found through the search: refused on the page.
		await page.goto(`/order/domain?q=${name}`);
		await page.getByTestId('transfer-own-domain-input').fill(name);
		await page.getByTestId('transfer-own-epp-input').fill('EPP-123');
		await page.getByTestId('transfer-own-add').click();
		await expect(page.getByTestId('transfer-own-error')).toContainText(name);

		// Typed in without a search: the server refuses it and the cart says why.
		await page.goto('/order/domain');
		await page.getByTestId('transfer-own-domain-input').fill(name);
		await page.getByTestId('transfer-own-epp-input').fill('EPP-123');
		await page.getByTestId('transfer-own-add').click();
		await page.goto('/order/cart');
		await page.getByTestId('checkout-submit').click();
		await expect(page.getByTestId('checkout-error')).toContainText('is not registered yet', {
			timeout: 15_000
		});
	});

	test('a cart from before the EPP code was required cannot be checked out', async ({
		page,
		context
	}) => {
		const name = takenName();
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await page.goto('/order/cart');
		await page.evaluate((domain) => {
			const item = {
				uid: 'old',
				item_type: 'domain_transfer',
				domain,
				cycle: 'annually',
				unit_price: 0,
				setup_fee: 0
			};
			localStorage.setItem('whcms.cart.v1', JSON.stringify({ items: [item], coupon: null }));
		}, name);
		await page.reload();
		await expect(page.getByTestId('cart-epp-missing-0')).toBeVisible();
		await expect(page.getByTestId('checkout-submit')).toBeDisabled();

		const res = await api.post(`${API_BASE}/api/v1/orders`, {
			headers: authHeaders(client.accessToken),
			data: {
				captcha_token: CAPTCHA_TOKEN,
				items: [{ item_type: 'domain_transfer', domain: name, domain_years: 1 }]
			}
		});
		expect(res.status()).toBe(422);
		expect(JSON.stringify((await res.json()).error)).toContain('items[0].epp_code');
	});

	test('an admin starts a failed transfer again with a new EPP code', async ({ page, context }) => {
		test.setTimeout(120_000);
		const id = await failedTransfer(api, client, takenName());

		await setSessionCookies(context, await adminToken(api));
		await page.goto(`/admin/domains/${id}`);
		await expect(page.getByTestId('domain-status')).toHaveText('pending_transfer');
		await page.getByTestId('admin-domain-register-epp').fill('RIGHT-CODE');
		await page.getByTestId('admin-domain-register-submit').click();

		await expect(async () => {
			await page.reload();
			await expect(page.getByTestId('domain-status')).toHaveText('active', { timeout: 1_000 });
		}).toPass({ timeout: 30_000 });
		await expect(page.getByTestId('admin-domain-register-panel')).toHaveCount(0);
	});

	test('an admin cancels a failed transfer and refunds it', async ({ page, context }) => {
		test.setTimeout(120_000);
		const id = await failedTransfer(api, client, takenName());

		await setSessionCookies(context, await adminToken(api));
		await page.goto(`/admin/domains/${id}`);
		await expect(page.getByTestId('admin-domain-refund-form')).toHaveCount(0);

		// The form also sends the dates, which are all empty for this domain.
		await page.locator('#field-status').selectOption('cancelled');
		await page.getByTestId('domain-settings-submit').getByRole('button').click();
		await expect(page.getByTestId('domain-status')).toHaveText('cancelled', { timeout: 15_000 });
		await expect(page.getByTestId('admin-domain-register-panel')).toHaveCount(0);
		await page.getByTestId('admin-domain-refund-submit').click();
		await page.getByTestId('admin-domain-refund-confirm').click();
		await expect(page.getByTestId('admin-domain-refunded')).toBeVisible({ timeout: 15_000 });
	});
});
