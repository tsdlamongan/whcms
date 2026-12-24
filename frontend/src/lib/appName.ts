import { page } from '$app/state';

/**
 * Brand name for page titles and chrome: PUBLIC_APP_NAME when it is set, else
 * the company name from the admin settings (loadBrand). Call it while rendering.
 */
export const appName = (): string => page.data.brand?.name ?? 'WHCMS';
