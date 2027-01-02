<script lang="ts">
	import { appName } from '$lib/appName';
	import DateText from '$lib/components/DateText.svelte';
	import { toast } from '$lib/stores/toast.svelte';
	import PriceScheduleForm from '../PriceScheduleForm.svelte';
	import { STATUS_BADGE, STATUS_LABEL } from '../schedule';
	import type { PageProps } from './$types';

	let { data, form }: PageProps = $props();
</script>

<svelte:head>
	<title>{data.schedule?.name ?? 'Scheduled Prices'} — {appName()} Admin</title>
</svelte:head>

{#if data.schedule && data.targets}
	<h1 class="hp-h1">
		{data.schedule.name}
		<span
			class={`hp-badge ${STATUS_BADGE[data.schedule.status]}`}
			style="vertical-align:middle"
			data-testid="schedule-status"
		>
			{STATUS_LABEL[data.schedule.status]}
		</span>
	</h1>

	{#if data.schedule.status === 'applied'}
		<div class="hp-alert-yellow" data-testid="schedule-applied-note">
			These became the normal prices on
			<DateText value={data.schedule.applied_at} mode="datetime" /> WIB. To change them again, edit
			<a style="text-decoration:underline" href="/admin/products">Products/Services</a> or
			<a style="text-decoration:underline" href="/admin/domains/pricing">Domain Pricing</a>, or
			schedule new prices.
		</div>
	{:else if data.schedule.status === 'active' && data.schedule.ends_at}
		<div class="hp-alert-yellow" data-testid="schedule-active-note">
			This promotion is running. Changes apply to new orders as soon as you save.
		</div>
	{/if}

	<PriceScheduleForm
		schedule={data.schedule}
		targets={data.targets}
		promos={data.promos}
		errorText={form?.errorMessage}
		submitLabel="Save Changes"
		onSuccess={() => toast.success('Schedule saved.')}
	/>
{:else}
	<div class="hp-alert-red" role="alert" data-testid="schedule-load-error">
		Could not load this schedule: {data.loadError}
	</div>
{/if}
