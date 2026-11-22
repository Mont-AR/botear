<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    title,
    onclose,
    children,
    actions,
    wide = false,
  }: { title: string; onclose: () => void; children: Snippet; actions: Snippet; wide?: boolean } = $props();

  let dialog: HTMLDialogElement;
  $effect(() => {
    dialog.showModal();
  });
</script>

<dialog bind:this={dialog} {onclose} class:wide>
  <!-- Enter activa el botón de envío, que ejecuta la acción con su `onclick`. -->
  <form onsubmit={(event) => event.preventDefault()}>
    <h2>{title}</h2>
    <div class="body">{@render children()}</div>
    <div class="actions">{@render actions()}</div>
  </form>
</dialog>

<style>
  dialog {
    border: 1px solid var(--line);
    border-radius: 12px;
    background: var(--surface);
    color: inherit;
    padding: 1.4rem;
    width: min(460px, calc(100vw - 2rem));
    box-shadow: var(--shadow);
  }
  dialog.wide { width: min(820px, calc(100vw - 2rem)); }
  dialog::backdrop { background: rgb(28 24 54 / 35%); }
  .body { display: grid; gap: 0.9rem; margin: 1rem 0 1.3rem; }
  .actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 0.5rem; }
</style>
