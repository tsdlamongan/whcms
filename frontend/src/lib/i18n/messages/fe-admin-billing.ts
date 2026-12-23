/** FE-ADMIN-BILLING namespace - admin invoices, transactions, reports, gateways. */
import type { Locale } from '../i18n.svelte';

const messages: Partial<Record<Locale, Record<string, unknown>>> = {
	id: {
		adminBilling: {
			create: {
				errClient: 'Pilih client terlebih dahulu.',
				errDueDate: 'Tanggal jatuh tempo wajib diisi.',
				errItems: 'Tambahkan minimal satu item dengan deskripsi.'
			},
			detail: {
				errAmount: 'Jumlah harus berupa angka positif.',
				errMethod: 'Metode pembayaran wajib diisi.'
			}
		}
	},
	en: {
		adminBilling: {
			create: {
				errClient: 'Please select a client first.',
				errDueDate: 'The due date is required.',
				errItems: 'Add at least one item with a description.'
			},
			detail: {
				errAmount: 'The amount must be a positive number.',
				errMethod: 'The payment method is required.'
			}
		}
	}
};

export default messages;
