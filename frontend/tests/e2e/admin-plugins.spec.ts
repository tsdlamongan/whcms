import { expect, test, type APIRequestContext } from './fixtures';
import {
	API_BASE,
	adminFindClientId,
	adminToken,
	authHeaders,
	clickBtn,
	loginApi,
	newApi,
	registerVerifyLogin,
	setSessionCookies,
	STAFF_EMAIL,
	STAFF_PASSWORD,
	type Client
} from './helpers';

/**
 * Admin → Plugins: installing decides what clients and admins can choose. The
 * seed installs every bundled plugin; other specs need them, so they come back.
 */

test.describe.configure({ mode: 'serial', timeout: 90_000 });

test.describe('admin plugins', () => {
	let api: APIRequestContext;
	let admin: string;
	let client: Client;
	let clientId: number;

	const setInstalled = (ref: string, installed: boolean) =>
		api.put(`${API_BASE}/api/v1/admin/plugins/${ref}`, {
			headers: authHeaders(admin),
			data: { installed }
		});

	async function createInvoice(amount: number): Promise<number> {
		const res = await api.post(`${API_BASE}/api/v1/admin/invoices`, {
			headers: authHeaders(admin),
			data: { client_id: clientId, items: [{ description: 'Plugins e2e', amount }] }
		});
		expect(res.ok(), await res.text()).toBeTruthy();
		return (await res.json()).data.id as number;
	}

	test.beforeAll(async () => {
		test.setTimeout(120_000);
		api = await newApi();
		admin = await adminToken(api);
		client = await registerVerifyLogin(api, 'plugins');
		clientId = await adminFindClientId(api, admin, client.email);
	});

	test.afterAll(async () => {
		await setInstalled('gateway/duitku', true);
		await setInstalled('server/directadmin', true);
		await api.dispose();
	});

	test('an uninstalled gateway is no longer offered to clients', async ({ page, context }) => {
		await setSessionCookies(context, admin);
		await page.goto('/admin/plugins');
		await clickBtn(page, 'plugin-gateway-duitku-uninstall');
		const dialog = page.getByRole('dialog');
		await expect(dialog).toContainText('Clients can no longer pay with Duitku');
		await dialog.getByRole('button', { name: 'Uninstall' }).click();
		await expect(page.getByTestId('plugin-gateway-duitku-install')).toBeVisible();

		await page.goto('/admin/gateways');
		await expect(page.getByTestId('gateway-winpay-save')).toBeVisible();
		await expect(page.getByTestId('gateway-duitku-save')).toHaveCount(0);

		// Amounts nobody else uses: the channel list is cached per amount.
		const invoiceId = await createInvoice(41_701);
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await page.goto(`/billing/invoices/${invoiceId}`);
		await expect(page.getByTestId('invoice-status')).toBeVisible();
		await expect(page.getByTestId('payment-method-BC')).toHaveCount(0);
		const forced = await api.post(`${API_BASE}/api/v1/invoices/${invoiceId}/pay`, {
			headers: authHeaders(client.accessToken),
			data: { method: 'BC', gateway: 'duitku' }
		});
		expect(forced.status(), 'nor accepted when a client asks for it directly').toBe(409);
	});

	test('installing it again brings it back with its settings', async ({ page, context }) => {
		await setSessionCookies(context, admin);
		await page.goto('/admin/plugins');
		await clickBtn(page, 'plugin-gateway-duitku-install');
		await expect(page.getByTestId('plugin-gateway-duitku')).toContainText('Installed');
		await page.getByRole('link', { name: 'Set up Duitku' }).click();
		await expect(page.getByTestId('gateway-duitku')).toContainText('Configured');

		const invoiceId = await createInvoice(41_702);
		await setSessionCookies(context, client.accessToken, client.refreshToken);
		await page.goto(`/billing/invoices/${invoiceId}`);
		await expect(page.getByTestId('payment-method-BC')).toBeVisible();
	});

	test('a control panel in use cannot be uninstalled', async ({ page, context }) => {
		await setSessionCookies(context, admin);
		await page.goto('/admin/plugins');
		await clickBtn(page, 'plugin-server-cpanel-uninstall');
		await page.getByRole('dialog').getByRole('button', { name: 'Uninstall' }).click();
		await expect(page.getByTestId('plugins-error')).toContainText('cPanel/WHM is still in use');
		await expect(page.getByTestId('plugin-server-cpanel')).toContainText('Installed');
	});

	test('only the admin role may change plugins', async () => {
		const staff = await loginApi(api, STAFF_EMAIL, STAFF_PASSWORD);
		const res = await api.put(`${API_BASE}/api/v1/admin/plugins/gateway/duitku`, {
			headers: authHeaders(staff.accessToken),
			data: { installed: false }
		});
		expect(res.status()).toBe(403);
	});
});
