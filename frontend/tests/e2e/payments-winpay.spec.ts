import { generateKeyPairSync } from 'node:crypto';
import { expect, test, type APIRequestContext, type Page } from './fixtures';
import {
	API_BASE,
	MOCK_BASE,
	adminFindClientId,
	adminToken,
	authHeaders,
	clickBtn,
	loginApi,
	newApi,
	payInvoiceViaMock,
	registerVerifyLogin,
	setSessionCookies,
	ADMIN_EMAIL,
	ADMIN_PASSWORD,
	type Client
} from './helpers';

/**
 * WinPay (backend/plugins/winpay) from the admin form to a paid invoice. The
 * mockserver checks our RSA signature on every request and signs its payment
 * notification with its own key, as the real API does. Keys are made per run.
 */

test.describe.configure({ mode: 'serial', timeout: 90_000 });

test.describe('WinPay gateway plugin', () => {
	let api: APIRequestContext;
	let admin: string;
	let client: Client;
	let clientId: number;

	async function createInvoice(amount: number): Promise<number> {
		const res = await api.post(`${API_BASE}/api/v1/admin/invoices`, {
			headers: authHeaders(admin),
			data: { client_id: clientId, items: [{ description: 'WinPay e2e', amount }] }
		});
		expect(res.ok(), `create invoice: ${await res.text()}`).toBeTruthy();
		return (await res.json()).data.id as number;
	}

	/** Picks a method on the invoice page and returns the order id sent to the gateway. */
	async function pay(page: Page, invoiceId: number, method: string): Promise<string> {
		await page.goto(`/billing/invoices/${invoiceId}`);
		await page.getByTestId(`payment-method-${method}`).click();
		await page.getByTestId('pay-button').click();
		await expect(page.getByTestId('payment-instructions')).toBeVisible({ timeout: 10_000 });
		const detail = await api.get(`${API_BASE}/api/v1/invoices/${invoiceId}`, {
			headers: authHeaders(client.accessToken)
		});
		const { transactions } = (await detail.json()).data as {
			transactions: { id: number; gateway: string; merchant_order_id: string }[];
		};
		const latest = transactions
			.filter((t) => t.gateway === 'winpay')
			.reduce((a, b) => (a.id > b.id ? a : b));
		return latest.merchant_order_id;
	}

	async function creditBalance(): Promise<number> {
		const res = await api.get(`${API_BASE}/api/v1/account/credit`, {
			headers: authHeaders(client.accessToken)
		});
		return (await res.json()).data.balance as number;
	}

	test.beforeAll(async () => {
		test.setTimeout(120_000);
		api = await newApi();
		admin = await adminToken(api);
		client = await registerVerifyLogin(api, 'winpay');
		clientId = await adminFindClientId(api, admin, client.email);
	});

	test.afterAll(async () => {
		// Without its key the plugin offers nothing, so other specs see Duitku only.
		await api.put(`${API_BASE}/api/v1/admin/gateways/winpay`, {
			headers: authHeaders(admin),
			data: { values: { private_key: '' } }
		});
		await api.dispose();
	});

	test('admin configures it from the generated form', async ({ page }) => {
		const { publicKey, privateKey } = generateKeyPairSync('rsa', { modulusLength: 2048 });
		const registered = await api.post(`${MOCK_BASE}/mock/winpay/merchant`, {
			data: {
				partner_id: 'e2e-partner',
				public_key: publicKey.export({ type: 'spki', format: 'der' }).toString('base64'),
				callback_url: `${API_BASE}/api/v1/webhooks/winpay`
			}
		});
		expect(registered.ok(), await registered.text()).toBeTruthy();
		const winpayKey = (await registered.json()).public_key as string;

		const session = await loginApi(api, ADMIN_EMAIL, ADMIN_PASSWORD);
		await setSessionCookies(page.context(), session.accessToken, session.refreshToken);
		await page.goto('/admin/gateways');
		const form = page.getByTestId('gateway-winpay');
		await expect(form).toContainText('Not Configured');
		await form.getByLabel('Partner ID').fill('e2e-partner');
		await form.getByLabel('Mode').selectOption('sandbox');
		await form
			.getByLabel('Your private key')
			.fill(privateKey.export({ type: 'pkcs8', format: 'pem' }).toString());
		await form.getByLabel('WinPay public key').fill(winpayKey);
		await form.getByLabel('QRIS', { exact: true }).check();
		await form.getByLabel('BCA Virtual Account').check();
		await form.getByLabel('Base URL').fill(MOCK_BASE);
		await clickBtn(page, 'gateway-winpay-save');
		await expect(form.getByText('Configured', { exact: true })).toBeVisible({ timeout: 10_000 });

		const res = await api.get(`${API_BASE}/api/v1/admin/gateways`, {
			headers: authHeaders(admin)
		});
		expect(await res.text(), 'the private key never leaves the server').not.toContain('BEGIN');
	});

	test('a virtual account is paid by a signed notification', async ({ page, context }) => {
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		const invoiceId = await createInvoice(31_501);
		const orderId = await pay(page, invoiceId, 'BCA');
		await expect(page.getByTestId('payment-va-number')).toHaveText(/^\s*22691\d{9}\s*$/);

		const paid = await api.post(`${MOCK_BASE}/mock/winpay/pay/${orderId}`);
		expect(await paid.json()).toEqual({
			callback_status: 200,
			callback_reply: { responseCode: '2002500', responseMessage: 'Successful' }
		});
		await page.reload();
		await expect(page.getByTestId('invoice-status')).toContainText(/lunas|paid/i);
	});

	test('QRIS shows the picture; paying after the invoice is settled becomes credit', async ({
		page,
		context
	}) => {
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		const amount = 31_502;
		const invoiceId = await createInvoice(amount);
		const orderId = await pay(page, invoiceId, 'QRIS');
		const qr = page.getByTestId('payment-qr-image');
		await expect(qr).toHaveAttribute('src', /\/scqr\/get_image_qr\?payid=/);
		await expect
			.poll(() => qr.evaluate((img: HTMLImageElement) => img.naturalWidth))
			.toBeGreaterThan(0);
		await page.reload();
		await expect(qr, 'the picture survives a reload').toBeVisible();

		await payInvoiceViaMock(api, client.accessToken, invoiceId, 'BC');
		const before = await creditBalance();
		const late = await api.post(`${MOCK_BASE}/mock/winpay/pay/${orderId}`);
		expect((await late.json()).callback_status).toBe(200);
		expect(await creditBalance()).toBe(before + amount);

		// WinPay repeats a notification until it is accepted: the second one is a no-op.
		const repeat = await api.post(`${MOCK_BASE}/mock/winpay/pay/${orderId}`);
		expect((await repeat.json()).callback_status).toBe(200);
		expect(await creditBalance()).toBe(before + amount);
	});

	test('a notification without a valid signature is refused', async () => {
		const res = await api.post(`${API_BASE}/api/v1/webhooks/winpay`, {
			headers: { 'X-Timestamp': '2026-01-01T00:00:00+07:00', 'X-Signature': 'AAAA' },
			data: { trxId: 'INV-1', additionalInfo: { channel: 'BCA' } }
		});
		expect(res.status()).toBe(400);
	});
});
