/** FE-ADMIN-CORE namespace - admin dashboard, clients, orders + admin nav labels. */
import type { Locale } from '../i18n.svelte';

const messages: Partial<Record<Locale, Record<string, unknown>>> = {
	id: {
		admincore: {
			clients: {
				createFailed: 'Gagal membuat client.',
				fillRequired: 'Lengkapi semua kolom wajib.',
				invalidAmount: 'Jumlah harus lebih besar dari 0.',
				reasonRequired: 'Alasan wajib diisi.',
				saveFailed: 'Gagal menyimpan perubahan.'
			}
		}
	},
	en: {
		admincore: {
			clients: {
				createFailed: 'Failed to create client.',
				fillRequired: 'Fill in all required fields.',
				invalidAmount: 'Amount must be greater than 0.',
				reasonRequired: 'Reason is required.',
				saveFailed: 'Failed to save changes.'
			}
		}
	}
};

export default messages;
