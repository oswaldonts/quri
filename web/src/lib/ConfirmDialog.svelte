<script lang="ts">
  import { confirmState } from './confirm.svelte'

  let dialog = $state<HTMLDialogElement>()
  const request = $derived(confirmState.current)

  $effect(() => {
    if (request && dialog && !dialog.open) dialog.showModal()
  })

  function finish(value: string | null) {
    const current = confirmState.current
    if (!current) return
    confirmState.current = null
    dialog?.close()
    current.resolve(value)
  }
</script>

{#if request}
  <dialog
    class="rd-dialog"
    bind:this={dialog}
    aria-labelledby="confirm-title"
    oncancel={(e) => (e.preventDefault(), finish(null))}
    onclick={(e) => e.target === dialog && finish(null)}
  >
    <div class="rd-panel__head">
      <span class="rd-label rd-accent" id="confirm-title">{request.title}</span>
      <button class="rd-alert__close" aria-label="Cerrar" onclick={() => finish(null)}>✕</button>
    </div>
    <div class="rd-panel__body"><p>{request.message}</p></div>
    <div class="rd-panel__foot">
      <button class="rd-btn rd-btn--ghost" onclick={() => finish(null)}>Cancelar</button>
      {#each request.choices as c (c.value)}
        <button class="rd-btn {c.danger ? 'rd-btn--danger' : 'rd-btn--primary'}" onclick={() => finish(c.value)}>{c.label}</button>
      {/each}
    </div>
  </dialog>
{/if}
