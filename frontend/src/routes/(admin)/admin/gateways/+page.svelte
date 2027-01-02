<script lang="ts">
	import { appName } from '$lib/appName';
	import { enhance } from '$app/forms';
	import { toast } from '$lib/stores/toast.svelte';
	import { untrack } from 'svelte';
	import GatewayForm from './GatewayForm.svelte';
	import type { PageProps } from './$types';

	let { data, form }: PageProps = $props();

	const manualForm = $derived(form?.action === 'manual' ? form : undefined);

	interface AccountRow {
		bankName: string;
		accountNumber: string;
		accountHolder: string;
	}

	function initialAccounts(): AccountRow[] {
		const rows = data.manual.accounts.map((a) => ({
			bankName: a.bank_name,
			accountNumber: a.account_number,
			accountHolder: a.account_holder
		}));
		return rows.length > 0 ? rows : [{ bankName: '', accountNumber: '', accountHolder: '' }];
	}

	let manualEnabled = $state(untrack(() => data.manual.enabled));
	let manualInstructions = $state(untrack(() => data.manual.instructions));
	let accounts = $state<AccountRow[]>(untrack(initialAccounts));
	let submittingManual = $state(false);

	function addAccount() {
		accounts.push({ bankName: '', accountNumber: '', accountHolder: '' });
	}

	function removeAccount(index: number) {
		accounts.splice(index, 1);
		if (accounts.length === 0) addAccount();
	}
</script>

<svelte:head>
	<title>Payment Gateways — {appName()} Admin</title>
</svelte:head>

<h1 class="hp-h1">Payment Gateways</h1>

<div class="hp-info">
	Clients see the payment methods of every configured gateway. Install or remove gateways under
	<a href="/admin/plugins">Plugins</a>.
</div>

{#if data.errorMessage}
	<div class="hp-alert-red">
		<i class="fas fa-exclamation-triangle" style="margin-right:8px"></i>{data.errorMessage}
	</div>
{/if}

{#each data.gateways as gateway (gateway.id)}
	<GatewayForm {gateway} error={form?.action === gateway.id ? (form.errorMessage ?? null) : null} />
{:else}
	{#if !data.errorMessage}
		<p class="hp-lead" data-testid="gateways-empty">
			No payment gateway is installed yet. Install one under <a href="/admin/plugins">Plugins</a>,
			or accept bank transfers below.
		</p>
	{/if}
{/each}

<div class="hp-panel" style="max-width:680px">
	<div class="hp-panel-hd">
		<span class="title" style="display:flex;align-items:center;gap:10px">
			<i class="fas fa-university" style="color:#bbb"></i>Manual / Bank Transfer
			<span class={`hp-badge ${manualEnabled ? 'active' : 'inactive'}`}>
				{manualEnabled ? 'Enabled' : 'Disabled'}
			</span>
		</span>
	</div>

	{#if manualForm?.errorMessage}
		<div class="hp-alert-red" style="margin:12px 18px 0">
			<i class="fas fa-exclamation-triangle" style="margin-right:8px"></i>{manualForm.errorMessage}
		</div>
	{/if}

	<div style="padding:18px">
		<form
			method="POST"
			action="?/manual"
			{@attach enhance(() => {
				submittingManual = true;
				return async ({ result, update }) => {
					submittingManual = false;
					if (result.type === 'success') toast.success('Changes saved successfully');
					await update({ reset: false, navigate: false });
				};
			})}
		>
			<div class="hp-formrow" data-testid="gateway-manual-enabled">
				<label for="gw-manual-enabled">Enabled</label>
				<div class="hp-field">
					<label class="hp-checkline">
						<input
							id="gw-manual-enabled"
							type="checkbox"
							name="enabled"
							bind:checked={manualEnabled}
						/>
						Offer Bank Transfer as a payment method at checkout
					</label>
					<div class="hp-help" style="margin-top:3px">
						Requires at least one bank account below to actually appear at checkout.
					</div>
				</div>
			</div>

			<div
				style="font-size:12px;font-weight:700;color:#666;text-transform:uppercase;margin:14px 0 6px"
			>
				Bank Accounts
			</div>
			<div data-testid="gateway-manual-accounts">
				{#each accounts as account, i (i)}
					<div
						class="hp-formrow"
						style="border:1px solid #e5e5e5;border-radius:3px;padding:10px;margin-bottom:8px"
						data-testid={`gateway-manual-account-${i}`}
					>
						<div
							style="display:grid;grid-template-columns:1fr 1fr 1fr auto;gap:8px;align-items:end"
						>
							<div class="hp-field">
								<label for={`gw-manual-bank-${i}`}>Bank Name</label>
								<input
									id={`gw-manual-bank-${i}`}
									class="hp-input"
									type="text"
									name={`bank_name_${i}`}
									bind:value={account.bankName}
									placeholder="BCA"
									data-testid={`gateway-manual-bank-name-${i}`}
								/>
							</div>
							<div class="hp-field">
								<label for={`gw-manual-acct-${i}`}>Account Number</label>
								<input
									id={`gw-manual-acct-${i}`}
									class="hp-input"
									type="text"
									name={`account_number_${i}`}
									bind:value={account.accountNumber}
									placeholder="1234567890"
									data-testid={`gateway-manual-account-number-${i}`}
								/>
							</div>
							<div class="hp-field">
								<label for={`gw-manual-holder-${i}`}>Account Holder</label>
								<input
									id={`gw-manual-holder-${i}`}
									class="hp-input"
									type="text"
									name={`account_holder_${i}`}
									bind:value={account.accountHolder}
									placeholder="PT WHCMS Hosting"
									data-testid={`gateway-manual-account-holder-${i}`}
								/>
							</div>
							<button
								type="button"
								class="hp-btn"
								onclick={() => removeAccount(i)}
								aria-label="Remove account"
								data-testid={`gateway-manual-remove-account-${i}`}
							>
								<i class="fas fa-trash"></i>
							</button>
						</div>
					</div>
				{/each}
			</div>
			<div class="hp-form-actions" style="justify-content:flex-start;margin-bottom:14px">
				<button
					type="button"
					class="hp-btn"
					onclick={addAccount}
					data-testid="gateway-manual-add-account"
				>
					<i class="fas fa-plus" style="margin-right:4px"></i>Add Account
				</button>
			</div>

			<div class="hp-formrow" data-testid="gateway-manual-instructions">
				<label for="gw-manual-instructions">Instructions</label>
				<div class="hp-field">
					<textarea
						id="gw-manual-instructions"
						class="hp-input"
						name="instructions"
						rows="3"
						bind:value={manualInstructions}
						placeholder="Include the invoice number in your transfer note."></textarea>
				</div>
			</div>

			<div class="hp-form-actions" style="justify-content:flex-end">
				<button type="submit" class="hp-btn hp-btn-primary" disabled={submittingManual}>
					<span data-testid="gateway-manual-save">Save Changes</span>
				</button>
			</div>
		</form>
	</div>
</div>
