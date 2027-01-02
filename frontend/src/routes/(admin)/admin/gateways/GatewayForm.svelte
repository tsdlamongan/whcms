<script lang="ts">
	import { enhance } from '$app/forms';
	import { toast } from '$lib/stores/toast.svelte';
	import type { Gateway } from './+page.server';

	let { gateway, error }: { gateway: Gateway; error: string | null } = $props();

	let secrets = $state<Record<string, string>>({});
	let cleared = $state<Record<string, boolean>>({});
	let submitting = $state(false);

	const id = $derived(`gateway-${gateway.id}`);
</script>

<div class="hp-panel" style="max-width:680px;margin-bottom:18px" data-testid={id}>
	<div class="hp-panel-hd">
		<h2 class="title" style="display:flex;align-items:center;gap:10px;margin:0">
			{gateway.name}
			<span class={`hp-badge ${gateway.configured ? 'active' : 'inactive'}`}>
				{gateway.configured ? 'Configured' : 'Not Configured'}
			</span>
		</h2>
	</div>

	{#if error}
		<div class="hp-alert-red" style="margin:12px 18px 0" role="alert">{error}</div>
	{/if}

	<form
		method="POST"
		action="?/gateway"
		style="padding:18px"
		{@attach enhance(() => {
			submitting = true;
			return async ({ result, update }) => {
				if (result.type === 'success') {
					toast.success('Changes saved successfully');
					secrets = {};
					cleared = {};
				}
				await update({ reset: false, navigate: false });
				submitting = false;
			};
		})}
	>
		<input type="hidden" name="gateway" value={gateway.id} />
		{#each gateway.fields as f (f.key)}
			{const input = $derived(`${id}-${f.key}`)}
			{const help = $derived(f.help ? `${input}-help` : undefined)}
			<div
				class="hp-formrow"
				data-testid={input}
				role={f.multiple ? 'group' : undefined}
				aria-labelledby={f.multiple ? `${input}-label` : undefined}
			>
				<svelte:element
					this={f.multiple ? 'span' : 'label'}
					class="hp-formlabel"
					id={`${input}-label`}
					for={f.multiple ? undefined : `${input}-input`}
				>
					{f.label}
					{#if f.required}<span style="color:#b52b27" aria-hidden="true">*</span>{/if}
				</svelte:element>
				<div class="hp-field">
					{#if f.multiple}
						<input type="hidden" name={`value:${f.key}`} value="" />
						{#each f.options ?? [] as o (o.value)}
							<label class="hp-checkline" style="padding:4px 0">
								<input
									type="checkbox"
									name={`value:${f.key}`}
									value={o.value}
									checked={f.value.split(',').includes(o.value)}
								/>
								{o.label}
							</label>
						{/each}
					{:else if f.options?.length}
						<select
							id={`${input}-input`}
							class="hp-select"
							name={`value:${f.key}`}
							value={f.value}
							required={f.required}
							aria-describedby={help}
						>
							{#each f.options as o (o.value)}
								<option value={o.value}>{o.label}</option>
							{/each}
						</select>
					{:else if f.secret}
						<svelte:element
							this={f.multiline ? 'textarea' : 'input'}
							id={`${input}-input`}
							class={f.multiline ? 'hp-textarea' : 'hp-input'}
							type={f.multiline ? undefined : 'password'}
							rows={f.multiline ? 5 : undefined}
							name={`secret:${f.key}`}
							value={secrets[f.key] ?? ''}
							oninput={(e: Event) => (secrets[f.key] = (e.currentTarget as HTMLInputElement).value)}
							autocomplete="off"
							disabled={cleared[f.key]}
							placeholder={f.set ? '•••••••• (leave blank to keep unchanged)' : 'Not set'}
							aria-describedby={help}
						></svelte:element>
						{#if f.stored}
							<label class="hp-checkline">
								<input
									type="checkbox"
									name={`clear:${f.key}`}
									bind:checked={cleared[f.key]}
									data-testid={`${input}-clear`}
								/>
								Clear the saved value
							</label>
						{/if}
					{:else if f.multiline}
						<textarea
							id={`${input}-input`}
							class="hp-textarea"
							name={`value:${f.key}`}
							rows="5"
							value={f.value}
							required={f.required}
							aria-describedby={help}></textarea>
					{:else}
						<input
							id={`${input}-input`}
							class="hp-input"
							name={`value:${f.key}`}
							value={f.value}
							required={f.required}
							aria-describedby={help}
						/>
					{/if}
					{#if f.help}<div class="hp-help" style="margin-top:3px" id={help}>{f.help}</div>{/if}
				</div>
			</div>
		{/each}

		<div class="hp-form-actions" style="justify-content:flex-end">
			<button
				type="submit"
				class="hp-btn hp-btn-primary"
				disabled={submitting}
				aria-busy={submitting}
				data-testid={`${id}-save`}
			>
				{submitting ? 'Saving…' : 'Save Changes'}
			</button>
		</div>
	</form>
</div>
