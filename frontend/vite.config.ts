import adapter from '@sveltejs/adapter-node';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

// Client area theme, a folder in src/themes (docs/THEMES.md).
const theme = process.env.THEME || 'default';
if (!existsSync(new URL(`src/themes/${theme}/index.ts`, import.meta.url))) {
	throw new Error(`THEME=${theme}: src/themes/${theme}/index.ts does not exist`);
}

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			adapter: adapter()
		})
	],
	// SvelteKit 3 no longer generates `$lib`; keep it as an alias instead of
	// rewriting ~250 imports to the `#lib` subpath-import form. TypeScript reads
	// the same two from `paths` in tsconfig.json.
	resolve: {
		alias: {
			$lib: fileURLToPath(new URL('src/lib', import.meta.url)),
			$theme: fileURLToPath(new URL(`src/themes/${theme}`, import.meta.url))
		}
	},
	server: {
		port: 5173,
		strictPort: true
	},
	preview: {
		port: 5173,
		strictPort: true
	}
});
