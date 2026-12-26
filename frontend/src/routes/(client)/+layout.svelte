<script lang="ts">
	import { Shell } from '$theme';
	import type { LayoutProps } from './$types';

	let { data, children }: LayoutProps = $props();
</script>

<Shell variant="client" user={data.user}>
	{@render children()}
</Shell>
