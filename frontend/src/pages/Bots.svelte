<script lang="ts">
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import ServiceIcon from '../lib/components/ServiceIcon.svelte';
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
    service = SERVICE_IDS[0];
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
      <p>A bot connects a flow to a messaging service: WhatsApp, Telegram, or Slack. Each bot uses one service and one flow.</p>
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
                <span class="service">
                  <ServiceIcon service={bot.service} size={22} />
                  <span>
                    {SERVICES[bot.service].label}
                    {#if botAddress(bot)}<span class="hint block">{botAddress(bot)}</span>{/if}
                  </span>
                </span>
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
    <fieldset class="services">
      <legend>Service</legend>
      {#each SERVICE_IDS as id (id)}
        {@const option = SERVICES[id]}
        <label class="service-option" class:selected={service === id}>
          <input type="radio" name="service" value={id} bind:group={service} />
          <ServiceIcon service={id} />
          <span class="option-text">
            <strong>{option.label}</strong>
            <span class="hint">{option.description}</span>
            <span class="traits">
              {#each option.traits as trait (trait)}<span class="badge">{trait}</span>{/each}
            </span>
          </span>
        </label>
      {/each}
      <span class="hint">You can't change a bot's service after you create it.</span>
    </fieldset>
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
  .service { display: flex; align-items: center; gap: 0.55rem; }

  .services { display: grid; gap: 0.5rem; border: 0; margin: 0; padding: 0; min-width: 0; }
  legend { padding: 0; margin-bottom: 0.4rem; font-weight: 500; }
  .service-option {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.7rem 0.8rem;
    border: 1px solid var(--line-control);
    border-radius: var(--radius);
    cursor: pointer;
    font-weight: 400;
  }
  .service-option:hover { background: var(--bg); }
  .service-option.selected { border-color: var(--accent); background: var(--selected); box-shadow: 0 0 0 1px var(--accent); }
  .service-option:has(input:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
  /* El radio queda para el teclado y los lectores de pantalla; la tarjeta muestra la selección. */
  .service-option input { position: absolute; opacity: 0; width: 1px; height: 1px; pointer-events: none; }
  .option-text { display: grid; gap: 0.2rem; min-width: 0; }
  .traits { display: flex; flex-wrap: wrap; gap: 0.3rem; margin-top: 0.15rem; }
</style>
