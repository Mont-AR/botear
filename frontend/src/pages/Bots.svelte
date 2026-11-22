<script lang="ts">
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import { router } from '../lib/router.svelte';
  import { botAddress, CONNECTION_LABELS, SERVICE_IDS, SERVICES } from '../lib/services';
  import { store } from '../lib/store.svelte';
  import type { ServiceId } from '../lib/types';

  let creating = $state(false);
  let name = $state('');
  let flowId = $state('');
  let service = $state<ServiceId>(SERVICE_IDS[0]);

  const bots = $derived(store.data.bots);
  const flows = $derived(store.data.flowOptions);
  const canView = $derived(store.can('bots.view'));
  const canCreate = $derived(store.can('bots.create'));
  const flowName = (id: string) => flows.find((flow) => flow.id === id)?.name ?? 'Unknown flow';

  function openCreate() {
    flowId = flows[0]?.id ?? '';
    creating = true;
  }

  async function create() {
    const bot = await store.run(() => api.createBot({ name, flowId, service }), 'Bot created. Now connect it.');
    if (bot) {
      creating = false;
      name = '';
      router.go(`/bots/${bot.id}/settings`);
    }
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Bots</h1>
      <p>A bot connects a flow to a service. Each bot uses one service and one flow.</p>
    </div>
    {#if canCreate}
      <button class="btn primary" disabled={flows.length === 0} onclick={openCreate}>Create bot</button>
    {/if}
  </div>

  {#if !canView}
    <div class="card empty">
      <h2>You don't have permission to view bots</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else if bots.length === 0}
    <div class="card empty">
      <h2>No bots yet</h2>
      <p>{flows.length === 0 ? 'Create a flow first so you can connect it.' : 'Create one and connect it to your flow.'}</p>
    </div>
  {:else}
    <div class="card table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Service</th>
            <th scope="col">Flow</th>
            <th scope="col">Connection</th>
            <th scope="col">Status</th>
          </tr>
        </thead>
        <tbody>
          {#each bots as bot (bot.id)}
            {@const connection = CONNECTION_LABELS[bot.connection.status]}
            <tr class="bot">
              <td><a class="name" href={`#/bots/${bot.id}`}>{bot.name}</a></td>
              <td>
                {SERVICES[bot.service].label}
                {#if botAddress(bot)}<span class="hint block">{botAddress(bot)}</span>{/if}
              </td>
              <td>{flowName(bot.flowId)}</td>
              <td><span class="badge {connection.tone}"><span class="dot"></span>{connection.label}</span></td>
              <td>
                {#if bot.status === 'active'}
                  <span class="badge ok"><span class="dot"></span>Active</span>
                {:else}
                  <span class="badge warn"><span class="dot"></span>Paused</span>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>

{#if creating}
  <Modal title="Create bot" onclose={() => (creating = false)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={name} autofocus placeholder="e.g. Support" />
    </label>
    <label class="field">
      Service
      <select bind:value={service}>
        {#each SERVICE_IDS as id (id)}
          <option value={id}>{SERVICES[id].label}</option>
        {/each}
      </select>
      <span class="hint">You can't change a bot's service after you create it.</span>
    </label>
    <label class="field">
      Flow
      <select bind:value={flowId}>
        {#each flows as flow (flow.id)}
          <option value={flow.id}>{flow.name}</option>
        {/each}
      </select>
    </label>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (creating = false)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!name.trim() || !flowId} onclick={create}>Create</button>
    {/snippet}
  </Modal>
{/if}

<style>
  table { min-width: 720px; }
  .bot { position: relative; }
  .bot:hover td { background: var(--bg); }
  .name { color: var(--text); font-weight: 550; text-decoration: none; }
  /* Toda la fila abre el bot. */
  .name::after { content: ''; position: absolute; inset: 0; }
  .name:hover { color: var(--accent); }
  .block { display: block; }
</style>
