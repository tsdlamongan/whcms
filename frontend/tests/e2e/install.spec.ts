import { execFile, execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { mkdirSync, openSync, readFileSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';
import { expect, test } from './fixtures';

/**
 * Installation wizard (docs/CONTRACTS.md §15) - app-level phase. A normal spec
 * can't cover it: the shared `make up` stack is always already "installed"
 * once cmd/seed runs, so the wizard needs a FRESH, not-yet-installed instance.
 *
 * So it stands up a throwaway Postgres DB, a second `cmd/api` process (migrated,
 * NOT seeded -> no admin -> not installed) and a second frontend pointed at it,
 * then drives the whole lifecycle against the real binary: the wizard creates
 * the first admin and saves the site settings in the browser; the API checks the
 * second-admin CONFLICT guard and that settings are not writable anonymously.
 *
 * Two hard-won environment notes (see e2e-stack-gotchas memory #8):
 *  - HTTP is done with `curl` via subprocess, NOT Node's global `fetch`.
 *    Calling `fetch` (undici) from inside a Playwright worker on this machine
 *    deterministically SIGKILLs the worker (bisected: sleeping/spawning/psql/
 *    go-build are all fine, only `fetch` triggers it - no OS jetsam log). curl
 *    is a plain subprocess and works, same as the psql calls here.
 *  - It runs LAST and alone (playwright.config.ts: the last project, and
 *    `workers: 1`).
 */

const REPO_ROOT = path.resolve(import.meta.dirname, '../../..');
const BACKEND_DIR = path.join(REPO_ROOT, 'backend');
const apiBinPath = path.join(os.tmpdir(), `whcms-install-spec-api-${process.pid}`);

const API_PORT = 8093;
const API_BASE = `http://localhost:${API_PORT}`;
const UI_PORT = 8094;
const UI_BASE = `http://localhost:${UI_PORT}`;
const FRONTEND_DIR = path.join(REPO_ROOT, 'frontend');
const UI_LOG = path.join(REPO_ROOT, '.stack', 'install-ui.log'); // CI uploads .stack/*.log

const MAINT_DATABASE_URL = 'postgres://root:postgres@localhost:5432/postgres?sslmode=disable';
const dbName = `whmcs_e2e_install_${Date.now()}_${Math.floor(Math.random() * 100000)}`;
const DATABASE_URL = `postgres://root:postgres@localhost:5432/${dbName}?sslmode=disable`;

const adminEmail = `install-admin-${Date.now()}@example.test`;
const adminPassword = 'InstallWizard!2026';
const setupCode = 'E2E-SETUP-CODE';

const run = promisify(execFile);

let apiProc: ChildProcess | undefined;
let uiProc: ChildProcess | undefined;

interface Envelope<T> {
	data: T | null;
	error: { code: string; message: string } | null;
}

const STATUS_MARKER = '\n__HTTP_STATUS__:';

/**
 * The auth endpoints rate-limit per client IP (30 req/min, a Redis counter
 * shared with the shared-stack API, which has just served the whole suite from
 * 127.0.0.1). This spec runs last and would inherit a saturated window, so it
 * presents its own address (the API trusts X-Forwarded-For from loopback);
 * TEST-NET-2, never routable.
 */
const CLIENT_IP = '198.51.100.77';

/**
 * One HTTP call via curl (see file header for why not `fetch`). Returns the
 * parsed envelope + HTTP status. curl runs without -f, so 4xx/5xx still
 * resolve (we assert on the CONFLICT 409 below).
 */
async function api<T>(
	method: 'GET' | 'POST',
	pathname: string,
	body?: unknown,
	token?: string
): Promise<{ status: number; env: Envelope<T> }> {
	const args = [
		'-sS',
		'-X',
		method,
		`${API_BASE}${pathname}`,
		'-H',
		`x-forwarded-for: ${CLIENT_IP}`,
		'-w',
		`${STATUS_MARKER}%{http_code}`
	];
	if (body !== undefined) {
		args.push('-H', 'content-type: application/json', '-d', JSON.stringify(body));
	}
	if (token) args.push('-H', `authorization: Bearer ${token}`);
	const { stdout } = await run('curl', args);
	const idx = stdout.lastIndexOf(STATUS_MARKER);
	const rawBody = stdout.slice(0, idx);
	const status = Number(stdout.slice(idx + STATUS_MARKER.length).trim());
	return { status, env: JSON.parse(rawBody) as Envelope<T> };
}

async function waitForHealth(pathname: string, tries = 90, base = API_BASE): Promise<void> {
	let lastError = '';
	for (let i = 0; i < tries; i++) {
		try {
			await run('curl', ['-fsS', '-o', '/dev/null', `${base}${pathname}`]);
			return;
		} catch (err) {
			lastError = (err as { stderr?: string }).stderr ?? String(err); // not up yet
		}
		await new Promise((r) => setTimeout(r, 1000));
	}
	throw new Error(`${base}${pathname} did not become healthy within ${tries}s: ${lastError}`);
}

function killByPort(port: number) {
	try {
		const pids = execFileSync('lsof', ['-ti', `:${port}`], { encoding: 'utf-8' }).trim();
		for (const pid of pids.split('\n').filter(Boolean)) {
			try {
				process.kill(Number(pid), 'SIGKILL');
			} catch {
				// already dead
			}
		}
	} catch {
		// nothing listening
	}
}

test.beforeAll(async () => {
	test.setTimeout(180_000);

	await run('psql', [
		MAINT_DATABASE_URL,
		'-v',
		'ON_ERROR_STOP=1',
		'-c',
		`CREATE DATABASE ${dbName};`
	]);

	// Build once and exec the binary directly rather than `go run` (which would
	// keep the Go toolchain resident as an extra parent process). Awaited (not
	// execFileSync) so the compile never blocks the worker's event loop.
	await run('go', ['build', '-o', apiBinPath, './cmd/api'], { cwd: BACKEND_DIR });

	// detached + stdio:'ignore' fully decouples the backend from the Playwright
	// worker (own process group; no output piped into the worker's stdout).
	apiProc = spawn(apiBinPath, [], {
		detached: true,
		stdio: 'ignore',
		env: {
			...process.env,
			APP_ENV: 'development',
			APP_PORT: String(API_PORT),
			APP_BASE_URL: API_BASE,
			FRONTEND_URL: API_BASE,
			// Well-known dev-only values (deny-listed for production in
			// config.wellKnownDevSecrets) that satisfy config.LoadFrom's
			// required-secret checks, so config.Load() succeeds and the
			// pre-boot bootstrap phase never triggers here.
			JWT_SECRET: 'wXRw37nkVMhtvXKYd0msDNfPxAUJTEWb4a/4NtUssF8=',
			APP_ENCRYPTION_KEY: '2lhQfX4SZlR+sa1rt6gStNc8wIg1nDu27sngf0KcgW8=',
			DATABASE_URL,
			INSTALL_CODE: setupCode,
			// Shares the local Redis/RustFS with the make-up stack (harmless - the
			// throwaway DB is what makes this a distinct, uninstalled instance).
			REDIS_ADDR: 'localhost:6379',
			RUSTFS_ENDPOINT: 'http://localhost:9000',
			RUSTFS_ACCESS_KEY: 'rustfsadmin',
			RUSTFS_SECRET_KEY: 'rustfsadmin',
			RUSTFS_BUCKET: 'whmcs',
			RUSTFS_USE_SSL: 'false',
			MAIL_DRIVER: 'log',
			WORKER_CONCURRENCY: '1',
			ADMIN_ALERT_EMAIL: 'admin-alerts@example.test'
		}
	});
	apiProc.unref();
	await waitForHealth('/healthz');
	await waitForHealth('/readyz');

	// Launched like scripts/stack.sh start_frontend: only what the BFF needs,
	// never the backend secrets this worker carries.
	const keep = /^(PATH|HOME|USER|SHELL|TERM|LANG|LC_ALL|TMPDIR|NODE_OPTIONS|PUBLIC_.*)$/;
	const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => keep.test(k)));
	mkdirSync(path.dirname(UI_LOG), { recursive: true });
	const log = openSync(UI_LOG, 'w');
	// Vite refuses a second dev server per project; this one is deliberate.
	uiProc = spawn('npm', ['run', 'dev', '--', '--port', String(UI_PORT), '--bypass-lock'], {
		cwd: FRONTEND_DIR,
		detached: true,
		stdio: ['ignore', log, log],
		env: { ...env, API_URL: API_BASE }
	});
	uiProc.unref();
	await waitForHealth('/install', 90, UI_BASE).catch((err: Error) => {
		throw new Error(`${err.message}\n--- ${UI_LOG}\n${readFileSync(UI_LOG, 'utf8').slice(-4000)}`);
	});
});

test.afterAll(async () => {
	uiProc?.kill('SIGKILL');
	killByPort(UI_PORT);
	apiProc?.kill('SIGKILL');
	killByPort(API_PORT);
	try {
		await run('rm', ['-f', apiBinPath]);
	} catch {
		// best-effort cleanup
	}
	try {
		await run('psql', [
			MAINT_DATABASE_URL,
			'-v',
			'ON_ERROR_STOP=1',
			'-c',
			`DROP DATABASE IF EXISTS ${dbName} WITH (FORCE);`
		]);
	} catch {
		// best-effort cleanup
	}
});

test('installation wizard: first admin and site settings, then both stay locked', async ({
	page
}) => {
	test.setTimeout(120_000);

	await test.step('a fresh, migrated-but-unseeded instance reports config-ready but not installed', async () => {
		const { status, env } = await api<{ config_ready: boolean; installed: boolean }>(
			'GET',
			'/api/v1/install/status'
		);
		expect(status).toBe(200);
		expect(env.data?.config_ready).toBe(true);
		expect(env.data?.installed).toBe(false);
	});

	await test.step('a visitor without the setup code cannot claim the first admin', async () => {
		const { status, env } = await api('POST', '/api/v1/install/admin', {
			email: 'intruder@example.test',
			password: 'IntruderPass!2026'
		});
		expect(status).toBe(403);
		expect(env.error?.code).toBe('FORBIDDEN');
	});

	await test.step('the wizard creates the first admin and saves the site settings', async () => {
		await page.goto(`${UI_BASE}/install`);
		// A cold dev server can take longer to hydrate than the fixture waits, and a
		// native (un-hydrated) post would skip the settings step.
		await page.waitForSelector('html[data-hydrated]', { state: 'attached', timeout: 60_000 });
		const adminStep = page.getByTestId('install-admin-step');
		await adminStep.locator('input[name="setup_code"]').fill('WRONG-CODE');
		await adminStep.locator('input[name="email"]').fill(adminEmail);
		await adminStep.locator('input[name="password"]').fill(adminPassword);
		await page.getByTestId('create-admin-btn').click();
		await expect(adminStep.getByRole('alert')).toContainText(/kode pemasangan salah/i);

		await adminStep.locator('input[name="setup_code"]').fill(setupCode);
		await adminStep.locator('input[name="password"]').fill(adminPassword);
		await page.getByTestId('create-admin-btn').click();

		const settingsStep = page.getByTestId('install-settings-step');
		await settingsStep.locator('input[name="company_name"]').fill('Acme Hosting E2E');
		await page.getByTestId('save-settings-btn').click();

		// Signed in by the previous step, so the finished wizard leaves /install.
		await expect(page).not.toHaveURL(/\/install/, { timeout: 30_000 });
	});

	await test.step('status now reports installed', async () => {
		const { env } = await api<{ installed: boolean }>('GET', '/api/v1/install/status');
		expect(env.data?.installed).toBe(true);
	});

	await test.step('a second admin-creation attempt is rejected with CONFLICT (the install guard)', async () => {
		const { status, env } = await api('POST', '/api/v1/install/admin', {
			email: `second-${Date.now()}@example.test`,
			password: 'AnotherPass!2026'
		});
		expect(status).toBe(409);
		expect(env.error?.code).toBe('CONFLICT');
	});

	await test.step('anonymous visitors cannot write site settings once installed', async () => {
		const { status, env } = await api('POST', '/api/v1/install/settings', {
			company_email: 'intruder@example.test'
		});
		expect(status).toBe(401);
		expect(env.error?.code).toBe('UNAUTHORIZED');
	});

	let accessToken = '';
	await test.step('the freshly created admin can actually log in with the admin role', async () => {
		const { status, env } = await api<{ access_token: string; user: { role: string } }>(
			'POST',
			'/api/v1/auth/login',
			{ email: adminEmail, password: adminPassword }
		);
		expect(status, JSON.stringify(env)).toBe(200);
		expect(env.data?.user.role).toBe('admin');
		accessToken = env.data?.access_token ?? '';
		expect(accessToken).toBeTruthy();
	});

	await test.step('the settings the wizard saved are stored', async () => {
		const { status, env } = await api('GET', '/api/v1/admin/settings', undefined, accessToken);
		expect(status).toBe(200);
		expect(JSON.stringify(env.data)).toContain('Acme Hosting E2E');
	});
});
