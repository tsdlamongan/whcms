/**
 * Asia/Jakarta wall-clock helpers for `datetime-local` inputs, shared by the
 * domain-snipe pages and the admin price schedules.
 */

/**
 * A `datetime-local` value ("2026-10-24T19:30") is wall-clock time with no
 * zone; the app is Asia/Jakarta everywhere (UTC+7, no DST), so pin it there
 * and send RFC 3339. Returns undefined for an empty or malformed value.
 */
export function jakartaToISO(local: string): string | undefined {
	const v = local.trim();
	if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(v)) return undefined;
	return `${v}:00+07:00`;
}

/** The `datetime-local` value of an ISO time in Asia/Jakarta; '' when missing. */
export function isoToJakarta(iso: string | null | undefined): string {
	if (!iso) return '';
	return new Date(Date.parse(iso) + 7 * 3_600_000).toISOString().slice(0, 16);
}
