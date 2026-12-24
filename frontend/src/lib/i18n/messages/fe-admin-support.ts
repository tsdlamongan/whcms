/**
 * i18n namespace for FE-ADMIN-SUPPORT - admin support & configuration pages:
 * /admin/tickets, /admin/departments, /admin/email-templates, /admin/logs/*,
 * /admin/staff, /admin/settings. Keys live under `adminsupport.*`.
 */
const messages = {
	id: {
		adminsupport: {
			common: {
				requiredField: 'Wajib diisi.'
			},
			tickets: {
				updateFailed: 'Gagal memperbarui tiket.',
				messageRequired: 'Pesan wajib diisi.'
			},
			staff: {
				emailRequired: 'Email wajib diisi.',
				passwordRequired: 'Kata sandi wajib diisi untuk akun baru.'
			}
		}
	},
	en: {
		adminsupport: {
			common: {
				requiredField: 'This field is required.'
			},
			tickets: {
				updateFailed: 'Failed to update ticket.',
				messageRequired: 'Message is required.'
			},
			staff: {
				emailRequired: 'Email is required.',
				passwordRequired: 'Password is required for new accounts.'
			}
		}
	}
};

export default messages;
