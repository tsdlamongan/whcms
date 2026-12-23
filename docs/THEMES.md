# Writing a theme

A theme changes how the client area looks: the portal, the store, the login
pages and everything a client sees after signing in. The admin area has its own
fixed style and does not follow the theme.

A theme is a folder in [`frontend/src/themes`](../frontend/src/themes) and is
chosen when the frontend is built:

```bash
THEME=midnight npm run build    # in frontend/
docker build -f deploy/Dockerfile.frontend --build-arg THEME=midnight .
```

For development, put `THEME=midnight` in `.env` and run `make up`. The build
stops when the folder does not exist. Two themes ship with the project:
`twentyone` (the default) and `midnight` (dark).

## Colours, font and shape

Copy `midnight`, rename the folder and change `theme.css`:

```css
/* frontend/src/themes/acme/theme.css */
.ca {
	--ca-primary: #0b6b4f;
	--ca-primary-hover: #095740;
	--ca-radius: 0;
	--ca-font: Georgia, serif;
}
```

```ts
// frontend/src/themes/acme/index.ts
import './theme.css';

export { default as Shell } from '$lib/components/ca/CaShell.svelte';
```

Every token and its default is at the top of
[`twentyone.css`](../frontend/src/lib/styles/twentyone.css). Set only the ones
you change. Tables, forms, badges and dialogs follow the same tokens.

Rules of your own go in the same file. Start each selector with `.ca`, or the
rule also changes the admin area.

Some tokens are used in pairs, so check the contrast of both sides:

| Text | On |
|---|---|
| `--ca-on-primary` | `--ca-primary`, `--ca-success`, `--ca-danger`, `--ca-warning`, `--ca-info`, `--ca-muted` |
| `--ca-text`, `--ca-text-soft`, `--ca-muted`, `--ca-link`, `--ca-primary` | `--ca-body`, `--ca-surface`, `--ca-surface-alt`, `--ca-hover` |
| `--ca-footer-text` | `--ca-footer-bg` |

Normal text needs 4.5:1. For a dark theme, use light accents and a dark
`--ca-on-primary`: shared components also use `--ca-surface` as the text colour
on solid buttons. Add `color-scheme: dark`, so that scrollbars, native controls
and the CAPTCHA turn dark as well.

## A different layout

`index.ts` exports `Shell`, the frame around every client page. To move the
menu or change the footer, copy
[`CaShell.svelte`](../frontend/src/lib/components/ca/CaShell.svelte) into your
theme folder, change its relative imports to `$lib/...`, and export the copy:

```ts
export { default as Shell } from './Shell.svelte';
```

Keep these parts of the copy:

- the props: `variant`, `user`, `breadcrumb`, `children` and `sidebar`;
- `class="ca"` on the outer element, because the tokens live there;
- the import of `twentyone.css`, unless you style every `.ca-*` class yourself;
- every `data-testid`, because the test suite finds elements by them.

Pages themselves are shared by all themes. If a page needs markup that your
theme cannot reach, open an issue instead of copying the page.

## Before you open a pull request

Set `THEME` in `.env.testing` to your theme and run:

```bash
make lint
make e2e
```

`make lint` also refuses a hardcoded colour in client area code, because no
theme could change it. Look at the home page, the store, the cart, an unpaid
invoice and the login page on a phone-sized window too, and attach screenshots.

## Logo and company name

These are settings, not part of a theme: **Setup → General Settings** in the
admin area.
