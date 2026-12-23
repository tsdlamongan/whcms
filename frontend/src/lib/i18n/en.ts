import type id from './id';

/** English dictionary - must mirror the shape of the `id` (default) dictionary. */
const en: typeof id = {
	common: {
		loading: 'Loading…',
		search: 'Search',
		noResults: 'No results',
		all: 'All',
		yes: 'Yes',
		no: 'No',
		optional: 'optional',
		welcome: 'Welcome, {name}'
	},
	nav: {
		home: 'Home',
		dashboard: 'Dashboard',
		services: 'Services',
		domains: 'Domains',
		support: 'Support'
	},
	auth: {
		login: 'Sign In',
		loginTitle: 'Sign in to your account',
		register: 'Register',
		email: 'Email address',
		password: 'Password',
		confirmPassword: 'Confirm password',
		totpCode: 'Authentication code (2FA)',
		totpHint: 'Fill this in if your account has two-factor authentication enabled.',
		forgotPassword: 'Forgot password?',
		resetPassword: 'Reset password',
		verifyEmail: 'Verify email',
		noAccount: "Don't have an account?",
		haveAccount: 'Already have an account?',
		fillAllFields: 'Email and password are required.',
		invalidCredentials: 'Invalid email or password.'
	},
	billing: {
		invoice: 'Invoice',
		invoiceNumber: 'Invoice #',
		dueDate: 'Due date',
		issuedDate: 'Issued date',
		paidAt: 'Paid at',
		subtotal: 'Subtotal',
		discount: 'Discount',
		creditBalance: 'Credit balance',
		total: 'Total',
		amount: 'Amount',
		payNow: 'Pay Now',
		addFunds: 'Add Funds',
		downloadPdf: 'Download PDF'
	},
	status: {
		active: 'Active',
		inactive: 'Inactive',
		pending: 'Pending',
		paid: 'Paid',
		unpaid: 'Unpaid',
		draft: 'Draft',
		overdue: 'Overdue',
		cancelled: 'Cancelled',
		refunded: 'Refunded',
		suspended: 'Suspended',
		terminated: 'Terminated',
		expired: 'Expired',
		fraud: 'Fraud',
		success: 'Success',
		failed: 'Failed',
		open: 'Open',
		answered: 'Answered',
		customer_reply: 'Customer Reply',
		on_hold: 'On Hold',
		closed: 'Closed',
		pending_transfer: 'Pending Transfer',
		queued: 'Queued',
		sent: 'Sent'
	},
	action: {
		save: 'Save',
		cancel: 'Cancel',
		close: 'Close',
		confirm: 'Confirm',
		delete: 'Delete',
		edit: 'Edit',
		next: 'Next',
		previous: 'Previous',
		filter: 'Filter',
		retry: 'Retry'
	},
	table: {
		empty: 'No data to display yet.',
		showing: 'Showing {from}–{to} of {total}',
		perPage: 'per page'
	},
	confirm: {
		title: 'Are you sure?',
		message: 'This action cannot be undone.'
	},
	toast: {
		error: 'Something went wrong. Please try again.'
	},
	footer: {
		copyright: '© {year} {name}. All rights reserved.'
	}
};

export default en;
