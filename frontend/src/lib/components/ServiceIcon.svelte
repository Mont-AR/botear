<script lang="ts">
  import { SERVICES } from '../services';
  import type { ServiceId } from '../types';

  let { service, size = 36 }: { service: ServiceId; size?: number } = $props();
</script>

<!-- Íconos simples en el color de cada marca. Son decorativos: el nombre siempre va al lado. -->
<span class="icon" style={`--color: ${SERVICES[service].color}; --size: ${size}px`} aria-hidden="true">
  <svg viewBox="0 0 24 24" fill="currentColor">
    {#if service === 'meta'}
      <path d="M12 3a9 9 0 0 0-7.8 13.5L3 21l4.6-1.2A9 9 0 1 0 12 3Zm4.6 12.4c-.2.6-1.1 1.1-1.6 1.2-.4 0-.9.1-2.9-.7-2.4-1-4-3.4-4.1-3.6-.1-.2-1-1.3-1-2.5s.6-1.8.9-2c.2-.3.5-.3.7-.3h.5c.2 0 .4 0 .6.5l.8 1.9c.1.2.1.3 0 .5l-.3.5-.4.4c-.1.1-.3.3-.1.5.2.3.7 1.2 1.6 1.9 1.1.9 2 1.2 2.3 1.4.3.1.4.1.6-.1l.8-1c.2-.2.4-.2.6-.1l1.8.9c.3.1.4.2.5.3 0 .1 0 .7-.3 1.3Z" />
    {:else if service === 'telegram'}
      <path d="M20.7 4.3 2.9 11.2c-1.2.5-1.2 1.2 0 1.5l4.5 1.4 1.7 5.3c.2.6.4.8.8.8s.6-.2.9-.5l2.2-2.1 4.6 3.4c.8.5 1.4.2 1.6-.8l3-14.1c.3-1.2-.4-1.8-1.5-1.3ZM9 13.8l8.8-5.6c.4-.3.8-.1.5.2l-7.3 6.6-.3 3.1L9 13.8Z" />
    {:else}
      <path d="M9.5 3a1.5 1.5 0 0 0-1.5 1.5V8H4.5a1.5 1.5 0 0 0 0 3H8v2H4.5a1.5 1.5 0 0 0 0 3H8v3.5a1.5 1.5 0 0 0 3 0V16h2v3.5a1.5 1.5 0 0 0 3 0V16h3.5a1.5 1.5 0 0 0 0-3H16v-2h3.5a1.5 1.5 0 0 0 0-3H16V4.5a1.5 1.5 0 0 0-3 0V8h-2V4.5A1.5 1.5 0 0 0 9.5 3ZM11 11h2v2h-2v-2Z" />
    {/if}
  </svg>
</span>

<style>
  .icon {
    display: inline-grid;
    place-items: center;
    flex: none;
    width: var(--size);
    height: var(--size);
    border-radius: calc(var(--size) / 4);
    background: var(--color);
    color: #fff;
  }
  svg { width: 60%; height: 60%; }
</style>
