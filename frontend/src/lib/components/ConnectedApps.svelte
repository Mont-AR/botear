<script lang="ts">
  import { onMount } from 'svelte';
  import { edition } from '$edition';
  import { auth } from '../api';
  import type { ConnectedApp } from '../oauth';
  import { store } from '../store.svelte';
  import Modal from './Modal.svelte';

  // Las apps que la persona aprobó desde el navegador. `available` dice si se pueden conectar así, y
  // es null hasta saberlo.
  let { available = $bindable(null) }: { available: boolean | null } = $props();

  let apps = $state<ConnectedApp[]>([]);
  let disconnecting = $state<ConnectedApp | null>(null);

  async function loadApps() {
    const result = await store.run(() => auth.connectedApps());
    apps = result?.apps ?? [];
    available = result?.available ?? false;
  }

  onMount(loadApps);

  async function disconnect() {
    if (!disconnecting) return;
    const app = disconnecting;
    disconnecting = null;
    await store.run(() => auth.disconnectApp(app.id), `${app.name} was disconnected.`);
    await loadApps();
  }

  const date = (value: string) => new Date(value).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
</script>

{#if available}
  <section class="section">
    <div class="section-head"><h2>Connected apps</h2></div>
    {#if apps.length === 0}
      <div class="card empty">
        <h2>No connected apps</h2>
        <p>
          {edition.organizations ? 'Apps you approve in this organization show up here' : 'Tools you sign in from show up here'}, so you can disconnect them.
        </p>
      </div>
    {:else}
      <div class="card">
        {#each apps as app (app.id)}
          <div class="row">
            <span class="row-text">
              {app.name}
              <span class="hint">connected {date(app.createdAt)} · {app.lastUsedAt ? `last used ${date(app.lastUsedAt)}` : 'never used'}</span>
            </span>
            <span class="row-control">
              <button class="btn small ghost" aria-label={`Disconnect ${app.name}`} onclick={() => (disconnecting = app)}>Disconnect</button>
            </span>
          </div>
        {/each}
      </div>
    {/if}
  </section>
{/if}

{#if disconnecting}
  <Modal title="Disconnect app" onclose={() => (disconnecting = null)}>
    <p>“{disconnecting.name}” will stop using Botear as you. To use it again, connect it again from the app.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (disconnecting = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={disconnect}>Disconnect</button>
    {/snippet}
  </Modal>
{/if}
