/** FE-ADMIN-OPS namespace - admin services, domains, servers, registrars. */
import type { Locale } from '../i18n.svelte';

const messages: Partial<Record<Locale, Record<string, unknown>>> = {
	id: {
		adminops: {
			services: {
				reasonRequired: 'Alasan wajib diisi.',
				productRequired: 'Pilih produk terlebih dahulu.',
				passwordRequired: 'Kata sandi baru wajib diisi.'
			},
			domains: {
				nsRequired: 'Minimal 2 nameserver wajib diisi.'
			},
			servers: {
				fillRequired: 'Lengkapi semua kolom wajib.',
				saveSuccess: 'Server berhasil disimpan.',
				groupNameRequired: 'Nama grup wajib diisi.'
			},
			registrars: {
				invalidConfig: 'Konfigurasi tidak valid.'
			}
		}
	},
	en: {
		adminops: {
			services: {
				reasonRequired: 'A reason is required.',
				productRequired: 'Select a product first.',
				passwordRequired: 'A new password is required.'
			},
			domains: {
				nsRequired: 'At least 2 nameservers are required.'
			},
			servers: {
				fillRequired: 'Fill in all required fields.',
				saveSuccess: 'Server saved successfully.',
				groupNameRequired: 'A group name is required.'
			},
			registrars: {
				invalidConfig: 'Invalid configuration.'
			}
		}
	}
};

export default messages;
