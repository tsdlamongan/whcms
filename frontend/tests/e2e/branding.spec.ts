import { expect, test } from './fixtures';
import { API_BASE, adminToken, authHeaders, newApi, setSessionCookies } from './helpers';

/** The client area header follows the company name and logo from General Settings. */
test('company name and logo from the admin settings show in the client area', async ({ page, context }) => {
	test.setTimeout(90_000);
	const api = await newApi();
	const token = await adminToken(api);
	const put = async (data: Record<string, string>) => {
		const res = await api.put(`${API_BASE}/api/v1/admin/settings`, { headers: authHeaders(token), data });
		expect(res.ok(), await res.text()).toBeTruthy();
	};
	const name = 'E2E Brand Hosting';
	const logo = 'http://localhost:9090/brand/logo.png';
	// PUBLIC_APP_NAME wins over the setting when the operator sets it.
	const shown = process.env.PUBLIC_APP_NAME || name;

	try {
		await setSessionCookies(context, token);
		await page.goto('/admin/settings');
		const form = page.getByTestId('settings-form-general');
		await form.locator('[name="company.name"]').fill(name);
		await form.locator('[name="company.logo_url"]').fill('logo.png');
		await page.getByTestId('settings-save-general').click();
		await expect(page.getByText(/invalid settings/i).first()).toBeVisible();

		await form.locator('[name="company.name"]').fill(name);
		await form.locator('[name="company.logo_url"]').fill('');
		await page.getByTestId('settings-save-general').click();
		// The frontend keeps the brand for 10 s, hence the reloads.
		await expect(async () => {
			await page.goto('/knowledgebase');
			await expect(page.getByTestId('app-name')).toHaveText(shown, { timeout: 500 });
		}).toPass({ timeout: 25_000 });
		await expect(page).toHaveTitle(new RegExp(shown));

		await put({ 'company.logo_url': logo });
		await expect(async () => {
			await page.goto('/knowledgebase');
			await expect(page.getByTestId('brand-logo')).toHaveAttribute('src', logo, { timeout: 500 });
		}).toPass({ timeout: 25_000 });
		await expect(page.getByTestId('brand-logo')).toHaveAttribute('alt', shown);
	} finally {
		await put({ 'company.name': 'WHCMS', 'company.logo_url': '' });
		await api.dispose();
		// Leave the default header behind for the next spec.
		await expect(async () => {
			await page.goto('/knowledgebase');
			await expect(page.getByTestId('app-name')).not.toHaveText(name, { timeout: 500 });
		}).toPass({ timeout: 25_000 });
	}
});
