import { defineConfig } from '@playwright/test';

export default defineConfig({
	testDir: 'tests/e2e',
	timeout: 30_000,
	// Run serially (one worker): every spec drives the SAME live stack, and many
	// flip its global settings (tax, captcha, email verification, snipe timings,
	// registrar balance), so two specs at once would see each other's changes.
	// To go faster add stacks, not workers: CI gives each `--shard` its own.
	workers: 1,
	use: {
		baseURL: 'http://localhost:5173'
	},
	// Two projects, run in this order (one worker):
	//
	// - `shared-stack`: every normal spec - they drive the one live stack
	//   (`make e2e`: mockserver + api + worker + frontend on :5173) that the
	//   webServer block below reuses.
	// - `isolated-install`: ONLY install.spec.ts. The shared stack is always
	//   already "installed" once cmd/seed runs, so the wizard needs its OWN
	//   fresh instance (throwaway DB, second `cmd/api`, second frontend). It
	//   comes last so its build and start-up don't load a spec under test.
	//
	// No `dependencies` between them: Playwright never splits a dependency
	// project, so `--shard` would run all of shared-stack in a single shard.
	projects: [
		{
			name: 'shared-stack',
			testIgnore: '**/install.spec.ts'
		},
		{
			name: 'isolated-install',
			testMatch: '**/install.spec.ts'
		}
	],
	webServer: {
		command: 'npm run dev',
		url: 'http://localhost:5173',
		reuseExistingServer: !process.env.CI,
		timeout: 120_000
	}
});
