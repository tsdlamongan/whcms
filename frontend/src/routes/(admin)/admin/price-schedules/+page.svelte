<script lang="ts">
	import { appName } from '$lib/appName';
	import { enhance } from '$app/forms';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import DateText from '$lib/components/DateText.svelte';
	import HpPager from '$lib/components/hp/HpPager.svelte';
	import { toast } from '$lib/stores/toast.svelte';
	import type { PageProps } from './$types';
	import { STATUS_BADGE, STATUS_LABEL, type PriceSchedule } from './schedule';

	let { data, form }: PageProps = $props();

	const total = $derived(data.meta?.total ?? data.schedules.length);
	const curPage = $derived(data.meta?.page ?? data.page);
	const perPage = $derived(data.meta?.per_page ?? data.perPage);
	const from = $derived(total === 0 ? 0 : (curPage - 1) * perPage + 1);
	const to = $derived(Math.min(curPage * perPage, total));

	let confirmOpen = $state(false);
	let deleting = $state(false);
	let deleteTarget = $state<PriceSchedule | null>(null);
	let deleteFormEl = $state<HTMLFormElement | null>(null);

	function askDelete(row: PriceSchedule) {
		deleteTarget = row;
		confirmOpen = true;
	}

	const deleteMessage = $derived.by(() => {
		const what = `Delete "${deleteTarget?.name ?? ''}"?`;
		if (deleteTarget?.status === 'active' && deleteTarget.ends_at) {
			return `${what} The promotion ends now and the normal prices return.`;
		}
		if (deleteTarget?.status === 'applied') {
			return `${what} The prices it set stay as they are.`;
		}
		return `${what} This cannot be undone.`;
	});
</script>

<svelte:head>
	<title>Scheduled Prices — {appName()} Admin</title>
</svelte:head>

<h1 class="hp-h1">Scheduled Prices</h1>
<p class="hp-lead">
	Change product and domain registration prices at a set time. Times are in WIB (Asia/Jakarta).
</p>

{#if data.listError}
	<div class="hp-alert-yellow" data-testid="schedule-list-error">
		<i class="fas fa-exclamation-triangle" style="margin-right:8px" aria-hidden="true"
		></i>{data.listError}
	</div>
{/if}
{#if form?.errorMessage}
	<div class="hp-alert-red" role="alert" data-testid="schedule-delete-error">
		<i class="fas fa-exclamation-triangle" style="margin-right:8px" aria-hidden="true"
		></i>{form.errorMessage}
	</div>
{/if}

<div class="hp-listbar">
	<div class="hp-count">{total} Records Found, Showing {from} to {to}</div>
	<a
		class="hp-btn hp-btn-primary"
		href="/admin/price-schedules/new"
		data-testid="schedule-create-link"
	>
		<i class="fas fa-plus" aria-hidden="true"></i>Schedule Prices
	</a>
</div>

<div class="hp-scroll">
	<table class="hp-table">
		<thead>
			<tr>
				<th>Name</th>
				<th style="width:160px">Starts</th>
				<th style="width:160px">Ends</th>
				<th class="c" style="width:80px">Prices</th>
				<th class="c" style="width:100px">Renewals</th>
				<th class="c" style="width:100px">Status</th>
				<th style="width:150px"></th>
			</tr>
		</thead>
		<tbody>
			{#each data.schedules as row (row.id)}
				<tr class="hp-row" data-testid={`row-schedule-${row.id}`}>
					<td><a class="cell-link" href={`/admin/price-schedules/${row.id}`}>{row.name}</a></td>
					<td><DateText value={row.starts_at} mode="datetime" /></td>
					<td>
						{#if row.ends_at}
							<DateText value={row.ends_at} mode="datetime" />
						{:else}
							Permanent
						{/if}
					</td>
					<td class="c">{row.item_count}</td>
					<td class="c">{!row.ends_at || row.apply_to_renewals ? 'New price' : 'Normal'}</td>
					<td class="c">
						<span class={`hp-badge ${STATUS_BADGE[row.status]}`}>{STATUS_LABEL[row.status]}</span>
					</td>
					<td style="white-space:nowrap">
						<a class="hp-btn" style="padding:5px 10px" href={`/admin/price-schedules/${row.id}`}>
							{row.status === 'applied' ? 'View' : 'Edit'}
						</a>
						<button
							type="button"
							class="hp-btn hp-btn-danger"
							style="padding:5px 10px"
							data-testid={`schedule-delete-${row.id}`}
							onclick={() => askDelete(row)}
						>
							Delete
						</button>
					</td>
				</tr>
			{:else}
				<tr>
					<td colspan="7" style="text-align:center;padding:28px;color:#666">
						No price changes scheduled. Use Schedule Prices to plan a promotion or a new price.
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

<HpPager page={curPage} {perPage} {total} />

<form
	method="POST"
	action="?/delete"
	hidden
	bind:this={deleteFormEl}
	{@attach enhance(() => {
		deleting = true;
		return async ({ result, update }) => {
			deleting = false;
			confirmOpen = false;
			if (result.type === 'success') toast.success('Schedule deleted.');
			await update({ navigate: false });
		};
	})}
>
	<input type="hidden" name="id" value={deleteTarget?.id ?? ''} />
</form>

<ConfirmDialog
	bind:open={confirmOpen}
	danger
	loading={deleting}
	title="Delete Schedule"
	message={deleteMessage}
	confirmLabel="Delete"
	onConfirm={() => deleteFormEl?.requestSubmit()}
/>
