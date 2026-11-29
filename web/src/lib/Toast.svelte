<script lang="ts">
  import { toast } from './toast.svelte'
</script>

{#if toast.message}
  {#key toast.id}
    <div class="toast" role="status">{toast.message}</div>
  {/key}
{/if}

<style>
  .toast {
    position: fixed;
    left: 1rem;
    bottom: 1rem;
    z-index: 60;
    max-width: min(24rem, calc(100vw - 2rem));
    padding: 0.7rem 1rem;
    border-radius: 8px;
    background: #1d1d1f;
    color: #fff;
    font-size: 0.9rem;
    box-shadow: 0 6px 24px rgb(0 0 0 / 0.3);
    animation: toast-in 0.18s ease-out;
  }
  @keyframes toast-in {
    from {
      opacity: 0;
      transform: translateY(0.5rem);
    }
  }
</style>
