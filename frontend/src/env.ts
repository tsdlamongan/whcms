import { defineEnvVars } from '@sveltejs/kit/env';

// Runtime environment variables (read when the server starts, not inlined at
// build time). Documented in .env.example at the repo root.
export const variables = defineEnvVars({
	API_URL: {
		description: 'Base URL of the Go API (server-side only)',
		schema: (value) => value || 'http://localhost:8080'
	},
	PUBLIC_APP_NAME: {
		public: true,
		description: 'Overrides the company name from the admin settings in page titles and UI chrome',
		schema: (value) => value || ''
	}
});
