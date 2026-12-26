/** FE-ADMIN-CATALOG namespace - admin products, product groups, coupons, configurable options. */
import type { Locale } from '../i18n.svelte';

const messages: Partial<Record<Locale, Record<string, unknown>>> = {
	id: {
		adcatalog: {
			products: {
				fillRequired: 'Nama, slug, tipe, dan grup wajib diisi.',
				noCycles: 'Aktifkan minimal satu siklus harga di tab Pricing sebelum menyimpan.',
				invalidPrice: 'Harga atau biaya setup tidak boleh negatif. Periksa kembali tab Pricing.',
				invalidTaxRate: 'Tarif pajak harus angka 0 sampai 100, atau dikosongkan.',
				createFailed: 'Gagal membuat produk.',
				pricingFailed: 'Produk tersimpan, tetapi harga gagal disimpan. Silakan coba simpan ulang.'
			},
			groups: {
				fillRequired: 'Nama dan slug wajib diisi.',
				deleteFailed: 'Gagal menghapus grup produk.'
			},
			coupons: {
				fillRequired: 'Kode dan nilai wajib diisi.',
				invalidPercentage: 'Persentase harus antara 1 dan 100.',
				invalidValue: 'Nilai harus lebih dari 0.',
				saveFailed: 'Gagal menyimpan kupon.',
				deleteFailed: 'Gagal menghapus kupon.'
			},
			options: {
				fillRequired: 'Nama wajib diisi.',
				deleteFailed: 'Gagal menghapus.'
			},
			specs: {
				fillRequired: 'Kunci dan kunci provisi wajib diisi.',
				deleteFailed: 'Gagal menghapus.'
			}
		}
	},
	en: {
		adcatalog: {
			products: {
				fillRequired: 'Name, slug, type and group are required.',
				noCycles: 'Enable at least one pricing cycle on the Pricing tab before saving.',
				invalidPrice: 'Prices or setup fees cannot be negative. Check the Pricing tab.',
				invalidTaxRate: 'Tax rate must be a number from 0 to 100, or blank.',
				createFailed: 'Failed to create the product.',
				pricingFailed: 'Product saved, but pricing failed to save. Please save again.'
			},
			groups: {
				fillRequired: 'Name and slug are required.',
				deleteFailed: 'Failed to delete the product group.'
			},
			coupons: {
				fillRequired: 'Code and value are required.',
				invalidPercentage: 'Percentage must be between 1 and 100.',
				invalidValue: 'Value must be greater than 0.',
				saveFailed: 'Failed to save the coupon.',
				deleteFailed: 'Failed to delete the coupon.'
			},
			options: {
				fillRequired: 'Name is required.',
				deleteFailed: 'Failed to delete.'
			},
			specs: {
				fillRequired: 'Key and provision key are required.',
				deleteFailed: 'Failed to delete.'
			}
		}
	}
};

export default messages;
