<script lang="ts">
	/**
	 * Promotion note for a price: the normal price crossed out and when the
	 * promotion ends. Renders nothing unless the promotion is a discount.
	 */
	import DateText from '$lib/components/DateText.svelte';
	import MoneyText from '$lib/components/MoneyText.svelte';
	import { t } from '$lib/i18n';

	interface Props {
		/** The price charged now. */
		amount: number;
		/** The normal price; undefined when no promotion is running. */
		regular?: number;
		/** ISO time the promotion ends. */
		endsAt?: string;
	}

	let { amount, regular, endsAt }: Props = $props();
</script>

{#if endsAt && regular !== undefined && regular > amount}
	<span class="ca-promo" data-testid="promo-note">
		<s><span class="sr-only">{t('orderfe.promo.regular')} </span><MoneyText amount={regular} /></s>
		<span class="ca-promo-until">
			{t('orderfe.promo.until')}
			<DateText value={endsAt} mode="datetime" />&nbsp;{t('orderfe.promo.wib')}
		</span>
	</span>
{/if}
