<script lang="ts">
  import { REAL_API } from '../lib/config';
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import { store } from '../lib/store.svelte';
  import { AI_PROVIDERS, type AiConnection, type AiProviderId } from '../lib/types';

  type Draft = { id: string | null; name: string; provider: AiProviderId; model: string; baseUrl: string; secret: string; secretSet: boolean };

  let draft = $state<Draft | null>(null);
  let removing = $state<AiConnection | null>(null);
  let testing = $state<string | null>(null);
  let replies = $state<Record<string, string>>({});

  const connections = $derived(store.data.aiConnections);
  const canSee = $derived(store.can('flows.view'));
  const provider = (id: AiProviderId) => AI_PROVIDERS.find((item) => item.id === id) ?? AI_PROVIDERS[0];
  const current = $derived(draft ? provider(draft.provider) : null);

  const open = (item?: AiConnection) => {
    draft = {
      id: item?.id ?? null,
      name: item?.name ?? '',
      provider: item?.provider ?? 'anthropic',
      model: item?.model ?? '',
      baseUrl: item && item.baseUrl !== provider(item.provider).defaultUrl ? item.baseUrl : '',
      secret: '',
      secretSet: !!item?.secretSet,
    };
  };

  async function save() {
    if (!draft) return;
    const { id, name, provider: providerId, model, baseUrl, secret } = draft;
    const saved = await store.run(() => api.saveAiConnection(id, { name, provider: providerId, model, baseUrl, secret }), 'Connection saved.');
    if (saved) draft = null;
  }

  async function remove() {
    if (!removing) return;
    const { id } = removing;
    await store.run(() => api.deleteAiConnection(id), 'Connection deleted.');
    removing = null;
  }

  async function test(connection: AiConnection) {
    testing = connection.id;
    const result = await store.run(() => api.testAiConnection(connection.id));
    testing = null;
    if (result) replies = { ...replies, [connection.id]: result.reply };
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>AI connections</h1>
      <p>The AI that answers in AI steps of your flows and helps you build flows by chat. Keys stay here and never appear in a flow.</p>
    </div>
    {#if store.isOwner}
      <button class="btn primary" onclick={() => open()}>Add connection</button>
    {/if}
  </div>

  {#if !canSee}
    <div class="card empty">
      <h2>You don't have permission to view AI connections</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else}
    {#if !store.isOwner}
      <p class="notice intro">Only the owner can change AI connections.</p>
    {/if}

    {#if connections.length === 0}
      <div class="card empty">
        <h2>No AI connections yet</h2>
        <p>Connect Claude, ChatGPT, DeepSeek or a model running in LM Studio.</p>
      </div>
    {:else}
      <div class="connections">
        {#each connections as connection (connection.id)}
          <section class="card connection" aria-label={connection.name}>
            <header>
              <div class="title">
                <h2>{connection.name}</h2>
                <p class="meta">{provider(connection.provider).name} · <code>{connection.model}</code></p>
                {#if connection.baseUrl !== provider(connection.provider).defaultUrl}
                  <p class="meta">{connection.baseUrl}</p>
                {/if}
              </div>
              {#if connection.secretSet}
                <span class="badge ok"><span class="dot"></span>Key saved</span>
              {:else if provider(connection.provider).keyRequired}
                <span class="badge">No key</span>
              {/if}
              {#if store.isOwner}
                <span class="buttons">
                  <button class="btn small" aria-label={`Test ${connection.name}`} disabled={testing === connection.id} onclick={() => test(connection)}>
                    {testing === connection.id ? 'Testing…' : 'Test'}
                  </button>
                  <button class="btn small" aria-label={`Edit ${connection.name}`} onclick={() => open(connection)}>Edit</button>
                  <button class="btn small ghost" aria-label={`Delete ${connection.name}`} onclick={() => (removing = connection)}>Delete</button>
                </span>
              {/if}
            </header>
            {#if replies[connection.id]}
              <p class="reply"><span class="hint">The model answered:</span> {replies[connection.id]}</p>
            {/if}
          </section>
        {/each}
      </div>
    {/if}
  {/if}
</div>

{#if draft && current}
  <Modal title={draft.id ? 'Edit connection' : 'Add connection'} onclose={() => (draft = null)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={draft.name} autofocus placeholder="Sales assistant" />
    </label>
    <label class="field">
      Provider
      <select bind:value={draft.provider}>
        {#each AI_PROVIDERS as item (item.id)}
          <option value={item.id}>{item.name}</option>
        {/each}
      </select>
    </label>
    <label class="field">
      Model
      <input bind:value={draft.model} spellcheck="false" placeholder={current.modelPlaceholder} />
      <span class="hint">Exactly as your provider shows it.</span>
    </label>
    <label class="field">
      {#if current.defaultUrl}
        <span>URL <span class="hint">(optional)</span></span>
      {:else}
        URL
      {/if}
      <input bind:value={draft.baseUrl} type="url" spellcheck="false" placeholder={current.defaultUrl || 'http://host.docker.internal:1234/v1'} />
      <span class="hint">
        {#if current.defaultUrl}
          Leave it empty to use {current.defaultUrl}.
        {:else}
          The address of LM Studio's local server, ending in /v1.{#if REAL_API}
            For LM Studio on this computer, use host.docker.internal instead of localhost.{/if}
        {/if}
      </span>
    </label>
    <label class="field">
      {#if current.keyRequired}
        API key
      {:else}
        <span>API key <span class="hint">(optional)</span></span>
      {/if}
      <input bind:value={draft.secret} type="password" autocomplete="off" placeholder={draft.secretSet ? 'Saved. Leave empty to keep it.' : ''} />
      <span class="hint">It can be replaced but never shown again.</span>
    </label>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (draft = null)}>Cancel</button>
      <button type="submit" class="btn primary" onclick={save}>Save</button>
    {/snippet}
  </Modal>
{/if}
{#if removing}
  <Modal title="Delete connection" onclose={() => (removing = null)}>
    <p>You're about to delete “{removing.name}” and its key. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (removing = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .intro { margin-bottom: 1rem; }
  .connections { display: grid; gap: 1rem; }
  .connection { overflow: hidden; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; padding: 0.9rem 1rem; }
  .title { flex: 1 1 14rem; min-width: 0; }
  h2 { font-size: 0.95rem; }
  .meta { margin: 0.1rem 0 0; color: var(--text-2); font-size: 0.82rem; overflow-wrap: anywhere; }
  .buttons { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.8rem; }
  .reply { margin: 0; padding: 0.75rem 1rem; border-top: 1px solid var(--line); font-size: 0.88rem; white-space: pre-wrap; }
</style>
