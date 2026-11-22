<script lang="ts">
  import Ellipsis from '@lucide/svelte/icons/ellipsis';
  import type { Snippet } from 'svelte';

  let { children }: { children: Snippet } = $props();

  let menu: HTMLDetailsElement;
</script>

<svelte:window
  onclick={(event) => {
    if (menu.open && !menu.contains(event.target as Node)) menu.open = false;
  }}
/>

<details class="more" bind:this={menu}>
  <summary class="btn" aria-label="More actions" title="More actions"><Ellipsis size={16} /></summary>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="items" onclick={() => (menu.open = false)}>
    {@render children()}
  </div>
</details>

<style>
  .more { position: relative; }
  summary { list-style: none; padding-inline: 0.5rem; }
  summary::-webkit-details-marker { display: none; }
  .items {
    position: absolute;
    right: 0;
    top: calc(100% + 4px);
    z-index: 20;
    min-width: 170px;
    padding: 0.25rem;
    display: grid;
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 8px;
    box-shadow: var(--shadow);
  }
  .items :global(button) {
    padding: 0.42rem 0.6rem;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--danger);
    font: 500 0.85rem var(--body);
    text-align: left;
    cursor: pointer;
  }
  .items :global(button:hover) { background: var(--danger-soft); }
</style>
