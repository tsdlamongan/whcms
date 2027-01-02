<script lang="ts">
	import { appName } from '$lib/appName';
	import { enhance, type SubmitFunction } from '$app/forms';
	import ConfirmDialog from '$lib/components/ConfirmDialog.svelte';
	import { toast } from '$lib/stores/toast.svelte';
	import type { PluginInfo } from './+page.server';
	import type { PageProps } from './$types';

	let { data, form }: PageProps = $props();

	const groups = $derived(
		[
			{ kind: 'gateway', title: 'Payment Gateways', settings: '/admin/gateways' },
			{ kind: 'server', title: 'Control Panels', settings: '/admin/servers' }
		].map((g) => ({ ...g, plugins: data.plugins.filter((p) => p.kind === g.kind) }))
	);

	// The plugin whose request is running, as "<kind>/<id>".
	let busy = $state('');
	let confirmOpen = $state(false);
	let target = $state<PluginInfo | null>(null);
	let uninstallForm = $state<HTMLFormElement>();

	const ref = (p: PluginInfo) => `${p.kind}/${p.id}`;

	const submit =
		(plugin: PluginInfo | null, done: string): SubmitFunction =>
		() => {
			busy = plugin ? ref(plugin) : '';
			return async ({ result, update }) => {
				busy = '';
				confirmOpen = false;
				if (result.type === 'success') toast.success(`${plugin?.name} ${done}`);
				await update({ navigate: false });
			};
		};

	const uninstallMessage = $derived(
		target?.kind === 'gateway'
			? `Clients can no longer pay with ${target.name}. Payments that already started are still completed, and the settings are kept.`
			: `${target?.name} can no longer be chosen for new servers and products.`
	);
</script>

<svelte:head>
	<title>Plugins — {appName()} Admin</title>
</svelte:head>

<h1 class="hp-h1">Plugins</h1>
<p class="hp-lead">
	These plugins are included in this version. Install the ones you need; no restart is required.
</p>

{#if form?.errorMessage || data.errorMessage}
	<div class="hp-alert-red" role="alert" data-testid="plugins-error">
		<i class="fas fa-exclamation-triangle" style="margin-right:8px" aria-hidden="true"
		></i>{form?.errorMessage ?? data.errorMessage}
	</div>
{/if}

{#if !data.errorMessage}
	{#each groups as group (group.kind)}
		<section
			class="hp-panel"
			style="max-width:780px;margin-bottom:18px"
			aria-labelledby={`plugins-${group.kind}`}
		>
			<div class="hp-panel-hd">
				<h2 class="title" id={`plugins-${group.kind}`}>{group.title}</h2>
			</div>
			<ul>
				{#each group.plugins as plugin (plugin.id)}
					{const testid = $derived(`plugin-${plugin.kind}-${plugin.id}`)}
					<li data-testid={testid}>
						<div class="about">
							<h3>
								{plugin.name}
								{#if plugin.installed}
									<span class="hp-stext green">
										<i class="fas fa-check" aria-hidden="true"></i> Installed
									</span>
								{/if}
							</h3>
							<p>{plugin.description}</p>
							<p class="by">
								By {plugin.author} ·
								<a
									href={plugin.url}
									target="_blank"
									rel="noopener noreferrer"
									aria-label={`More about ${plugin.name} (opens in a new tab)`}
								>
									More information
								</a>
							</p>
						</div>
						<div class="actions">
							{#if plugin.installed}
								<a class="hp-btn" href={group.settings} aria-label={`Set up ${plugin.name}`}>
									Set up
								</a>
								<button
									type="button"
									class="hp-btn"
									aria-label={`Uninstall ${plugin.name}`}
									disabled={busy !== ''}
									onclick={() => {
										target = plugin;
										confirmOpen = true;
									}}
									data-testid={`${testid}-uninstall`}
								>
									Uninstall
								</button>
							{:else}
								<form
									method="POST"
									action="?/set"
									{@attach enhance(submit(plugin, 'installed. Set it up to start using it.'))}
								>
									<input type="hidden" name="kind" value={plugin.kind} />
									<input type="hidden" name="id" value={plugin.id} />
									<input type="hidden" name="installed" value="true" />
									<button
										type="submit"
										class="hp-btn hp-btn-primary"
										aria-label={`Install ${plugin.name}`}
										disabled={busy !== ''}
										aria-busy={busy === ref(plugin)}
										data-testid={`${testid}-install`}
									>
										{busy === ref(plugin) ? 'Installing…' : 'Install'}
									</button>
								</form>
							{/if}
						</div>
					</li>
				{:else}
					<li>This version includes no plugins of this kind.</li>
				{/each}
			</ul>
		</section>
	{/each}
{/if}

<form
	method="POST"
	action="?/set"
	class="hidden"
	bind:this={uninstallForm}
	{@attach enhance((input) => submit(target, 'uninstalled.')(input))}
>
	<input type="hidden" name="kind" value={target?.kind ?? ''} />
	<input type="hidden" name="id" value={target?.id ?? ''} />
	<input type="hidden" name="installed" value="false" />
</form>

<ConfirmDialog
	bind:open={confirmOpen}
	danger
	loading={busy !== ''}
	title={`Uninstall ${target?.name ?? ''}`}
	message={uninstallMessage}
	confirmLabel="Uninstall"
	cancelLabel="Cancel"
	onConfirm={() => uninstallForm?.requestSubmit()}
/>

<style>
	h2,
	h3,
	li p,
	ul {
		margin: 0;
	}
	ul {
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 12px 20px;
		padding: 14px 18px;
	}
	li + li {
		border-top: 1px solid #eee;
	}
	.about {
		flex: 1 1 260px;
	}
	h3 {
		font-size: 15px;
		font-weight: 600;
	}
	h3 .hp-stext {
		margin-left: 8px;
		font-size: 12px;
	}
	.by {
		margin-top: 4px;
		color: #666;
		font-size: 12px;
	}
	.by a {
		color: var(--hp-link);
		text-decoration: underline;
	}
	.actions {
		display: flex;
		gap: 8px;
	}
	@media (max-width: 767px) {
		.actions .hp-btn {
			padding-block: 11px;
		}
	}
</style>
