/**
 * Shared Playwright test fixture: `page.goto` and `page.reload` also wait for
 * the root layout's hydration marker (`<html data-hydrated>`) before returning.
 *
 * Without this, a spec's first interaction after navigation can race client
 * hydration on slow machines (CI runners serve the frontend through the dev
 * server, so first hits compile on demand): the element is already in the
 * server-rendered DOM, Playwright clicks it, but no event listener exists
 * yet and the click is silently lost - tabs never switch, modals never open.
 *
 * The `request` fixture also gets a client IP of its own (see ownClientIp), and
 * `context` serves the CDN fonts and icons from memory (see serveCdnFile).
 *
 * Specs import { test, expect } from './fixtures' instead of
 * '@playwright/test'; everything else re-exports unchanged.
 */
import { test as base, type Page, type Route } from '@playwright/test';
import { ownClientIp } from './helpers';

export * from '@playwright/test';

/**
 * Wait for the current document to be hydrated. Also useful mid-test: a form
 * submit that itself raced hydration falls back to a NATIVE post, which loads
 * a fresh document whose pure-JS controls need hydration all over again.
 * Best effort: error pages or non-app URLs may never hydrate.
 */
export async function waitForHydration(page: Page): Promise<void> {
	await page
		.waitForSelector('html[data-hydrated]', { state: 'attached', timeout: 15_000 })
		.catch(() => {});
}

const CDN = /^https:\/\/(fonts\.googleapis|fonts\.gstatic|cdnjs\.cloudflare)\.com\//;
const cdnFiles = new Map<string, { headers: Record<string, string>; body: Buffer }>();

/**
 * Serve the web fonts and icons from memory after their first download. `load`
 * waits for them, and every test starts with an empty browser cache.
 */
async function serveCdnFile(route: Route): Promise<void> {
	const url = route.request().url();
	let file = cdnFiles.get(url);
	if (!file) {
		const response = await route.fetch().catch(() => null);
		if (!response?.ok()) return route.continue();
		// The body is already decompressed, so its encoding headers no longer apply.
		const { 'content-encoding': _e, 'content-length': _l, ...headers } = response.headers();
		file = { headers, body: await response.body() };
		cdnFiles.set(url, file);
	}
	await route.fulfill(file);
}

export const test = base.extend({
	context: async ({ context }, use) => {
		await context.route(CDN, serveCdnFile);
		await use(context);
		await context.unrouteAll({ behavior: 'ignoreErrors' });
	},
	request: async ({ playwright, baseURL }, use) => {
		const api = await playwright.request.newContext({ baseURL, extraHTTPHeaders: ownClientIp() });
		await use(api);
		await api.dispose();
	},
	page: async ({ page }, use) => {
		const originalGoto = page.goto.bind(page);
		page.goto = (async (url: string, options?: Parameters<typeof originalGoto>[1]) => {
			const response = await originalGoto(url, options);
			await waitForHydration(page);
			return response;
		}) as typeof page.goto;
		const originalReload = page.reload.bind(page);
		page.reload = async (options) => {
			const response = await originalReload(options);
			await waitForHydration(page);
			return response;
		};
		await use(page);
	}
});
