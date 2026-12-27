import { apiUrl } from '$lib/server/api';
import { error, redirect } from '@sveltejs/kit';
import type { RequestHandler } from './$types';

/**
 * Admin attachment download proxy. The browser cannot attach the Bearer token,
 * so this handler asks the Go API for the attachment and streams it back.
 *
 * Real upstream contract (backend/internal/modules/tickets/handler.go):
 *   GET /api/v1/admin/tickets/:id/attachments/:idx  (idx = position over the
 *   visible thread's attachments, as returned in each reply's
 *   AttachmentView.index - NOT a query-string object key, despite
 *   docs/RECONCILE.md's earlier guess).
 * Response is the file itself: the storage endpoint is usually not reachable
 * from the browser, so never redirect there.
 */
export const GET: RequestHandler = async (event) => {
	const user = event.locals.user;
	if (!user || (user.role !== 'admin' && user.role !== 'staff')) {
		redirect(303, `/login?redirect=${encodeURIComponent(event.url.pathname + event.url.search)}`);
	}

	const upstreamUrl = new URL(
		`${apiUrl()}/api/v1/admin/tickets/${event.params.id}/attachments/${event.params.idx}`
	);

	let upstream: Response;
	try {
		upstream = await event.fetch(upstreamUrl, {
			headers: {
				authorization: `Bearer ${event.locals.accessToken ?? ''}`,
				accept: 'application/json'
			},
			redirect: 'manual'
		});
	} catch {
		error(502, 'attachment service unreachable');
	}

	if (!upstream.ok) {
		error(upstream.status === 404 ? 404 : 502, 'attachment unavailable');
	}

	const headers = new Headers({ 'cache-control': 'private, no-store' });
	for (const name of ['content-type', 'content-disposition']) {
		const value = upstream.headers.get(name);
		if (value) headers.set(name, value);
	}
	return new Response(upstream.body, { status: 200, headers });
};
