export const TAX_RATE_ERROR = 'Tax rate must be a number from 0 to 100, or blank.';

/**
 * Reads the optional `tax_rate` percentage of an admin form: comma or point
 * decimals, null when blank (follow the inherited rate), NaN when invalid.
 */
export function parseTaxRate(form: FormData): number | null {
	const raw = String(form.get('tax_rate') ?? '')
		.trim()
		.replace(',', '.');
	if (raw === '') return null;
	const rate = Number(raw);
	return rate >= 0 && rate <= 100 ? rate : NaN;
}
