<script lang="ts">
	import { appName } from '$lib/appName';
	import PriceScheduleForm from '../PriceScheduleForm.svelte';
	import type { PageProps } from './$types';

	let { data, form }: PageProps = $props();
</script>

<svelte:head>
	<title>Schedule Prices — {appName()} Admin</title>
</svelte:head>

<h1 class="hp-h1">Schedule Prices</h1>
<p class="hp-lead">The new prices apply to orders placed after the start time.</p>

{#if data.targets}
	<PriceScheduleForm
		targets={data.targets}
		promos={data.promos}
		errorText={form?.errorMessage}
		submitLabel="Schedule Prices"
	/>
{:else}
	<div class="hp-alert-red" role="alert" data-testid="schedule-load-error">
		Could not load the current prices: {data.loadError}
	</div>
{/if}
