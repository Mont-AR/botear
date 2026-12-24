<script lang="ts">
  import { api } from '../lib/api';
  import { matchConnections, parseFlowFile } from '../lib/flowFile';
  import FlowAssistant from '../lib/components/FlowAssistant.svelte';
  import Modal from '../lib/components/Modal.svelte';
  import { router } from '../lib/router.svelte';
  import { store } from '../lib/store.svelte';
  import type { Flow } from '../lib/types';

  let creating = $state(false);
  let withAi = $state(false);
  let name = $state('');

  const flows = $derived(store.data.flows);
  const examples = $derived(store.data.examples);
  const canView = $derived(store.can('flows.view'));
  const canCreate = $derived(store.can('flows.create'));
  const canEdit = $derived(store.can('flows.edit'));

  const stats = (flow: Flow) => {
    const nodes = Object.values(flow.definition.nodes);
    const calls = nodes.filter((node) => node.kind === 'api').length;
    const ai = nodes.filter((node) => node.kind === 'ai').length;
    const back = nodes.filter((node) => node.kind === 'goto').length;
    const messages = nodes.length - calls - ai - back;
    const parts = [`${messages} ${messages === 1 ? 'message' : 'messages'}`];
    if (ai > 0) parts.push(`${ai} AI ${ai === 1 ? 'step' : 'steps'}`);
    if (back > 0) parts.push(`${back} go-back ${back === 1 ? 'step' : 'steps'}`);
    if (calls > 0) parts.push(`${calls} API ${calls === 1 ? 'call' : 'calls'}`);
    return parts.join(' · ');
  };
  const botUsing = (flow: Flow) => store.data.bots.find((bot) => bot.flowId === flow.id);

  let fileInput = $state<HTMLInputElement>();

  async function importFile(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    const result = await store.run(async () => {
      const parsed = parseFlowFile(await file.text());
      const { flow, missing } = matchConnections(parsed, { api: store.data.apiConnections, ai: store.data.aiConnections });
      const imported = await api.importFlow(flow);
      return { flow: imported.flow, missing: missing + imported.clearedConnections };
    });
    if (!result) return;
    const steps = result.missing === 1 ? '1 step needs' : `${result.missing} steps need`;
    store.notify(result.missing > 0 ? `Flow imported. ${steps} a connection: choose it in the editor.` : 'Flow imported.');
    router.go(`/flows/${result.flow.id}`);
  }

  async function create() {
    const flow = await store.run(() => api.createFlow(name));
    if (flow) {
      creating = false;
      name = '';
      router.go(`/flows/${flow.id}`);
    }
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Flows</h1>
      <p>A flow defines how the bot answers: a start message, its options, and the reply to each one.</p>
    </div>
    {#if canCreate}
      <div class="head-actions">
        <button class="btn" onclick={() => fileInput?.click()}>Import flow</button>
        <input bind:this={fileInput} type="file" accept=".json,application/json" hidden onchange={importFile} />
        <button class="btn" onclick={() => (withAi = true)}>Create with AI</button>
        <button class="btn primary" onclick={() => (creating = true)}>Create flow</button>
      </div>
    {/if}
  </div>

  {#if !canView}
    <p class="notice intro">You don't have permission to view your organization's flows. You can still try the examples.</p>
  {:else}
    <section>
      <h2>Your flows</h2>
      {#if !canEdit}
        <p class="notice">You can view and test these flows, but you don't have permission to edit them.</p>
      {/if}
      {#if flows.length === 0}
        <div class="card empty">
          <h3>No flows yet</h3>
          <p>Create one from scratch or start from an example.</p>
        </div>
      {:else}
        <div class="grid">
          {#each flows as flow (flow.id)}
            <a class="card flow" href={`#/flows/${flow.id}`}>
              <h3>{flow.name}</h3>
              <p>{flow.description || 'No description'}</p>
              <div class="meta">
                <span>{stats(flow)}</span>
                {#if botUsing(flow)}<span class="badge ok">In use: {botUsing(flow)?.name}</span>{/if}
              </div>
            </a>
          {/each}
        </div>
      {/if}
    </section>
  {/if}

  <section>
    <h2>Examples</h2>
    <div class="grid">
      {#each examples as flow (flow.id)}
        <a class="card flow example" href={`#/flows/${flow.id}`}>
          <div class="title"><h3>{flow.name}</h3><span class="badge">Example</span></div>
          <p>{flow.description}</p>
          <div class="meta"><span>{stats(flow)}</span></div>
        </a>
      {/each}
    </div>
  </section>
</div>

{#if withAi}
  <FlowAssistant onclose={() => (withAi = false)} />
{/if}

{#if creating}
  <Modal title="Create flow" onclose={() => (creating = false)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={name} autofocus placeholder="e.g. Sales desk" />
    </label>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (creating = false)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!name.trim()} onclick={create}>Create</button>
    {/snippet}
  </Modal>
{/if}

<style>
  section { display: grid; gap: 0.8rem; margin-bottom: 2.2rem; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(270px, 100%), 1fr)); gap: 0.9rem; }
  .flow {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding: 1rem;
    color: inherit;
    text-decoration: none;
    transition: border-color 0.15s, transform 0.15s;
  }
  .flow:hover { border-color: var(--accent); transform: translateY(-1px); }
  .flow p { color: var(--text-2); font-size: 0.9rem; flex: 1; }
  .title { display: flex; justify-content: space-between; align-items: flex-start; gap: 0.5rem; }
  .meta { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 0.4rem; font-size: 0.8rem; color: var(--text-3); margin-top: 0.3rem; }
  .intro { margin-bottom: 2.2rem; }
  .head-actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }
</style>
