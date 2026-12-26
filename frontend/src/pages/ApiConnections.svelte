<script lang="ts">
  import { REAL_API } from '../lib/config';
  import { DEMO_OPENAPI, api } from '../lib/api';
  import { schemaExample, schemaFields, schemaSummary } from '../lib/apiSchema';
  import Modal from '../lib/components/Modal.svelte';
  import Combobox from '../lib/components/Combobox.svelte';
  import { store } from '../lib/store.svelte';
  import type { ApiConnection, ApiEndpoint } from '../lib/types';

  type Draft = { id: string | null; name: string; baseUrl: string; authHeader: string; secret: string; secretSet: boolean };
  type EndpointDraft = {
    connectionId: string;
    id: string | null;
    method: ApiEndpoint['method'];
    path: string;
    description: string;
    responseExample: string;
    wasDetected: boolean;
  };

  let draft = $state<Draft | null>(null);
  let removing = $state<ApiConnection | null>(null);
  let endpointDraft = $state<EndpointDraft | null>(null);
  type Detecting = { connectionId: string; mode: 'url' | 'document'; url: string; document: string; searching: boolean };
  let detecting = $state<Detecting | null>(null);

  const connections = $derived(store.data.apiConnections);
  const canSee = $derived(store.can('flows.view'));

  const open = (item?: ApiConnection) => {
    draft = {
      id: item?.id ?? null,
      name: item?.name ?? '',
      baseUrl: item?.baseUrl ?? '',
      authHeader: item?.authHeader ?? '',
      secret: '',
      secretSet: !!item?.secretSet,
    };
  };

  const openEndpoint = (connectionId: string, item?: ApiEndpoint) => {
    endpointDraft = {
      connectionId,
      id: item?.id ?? null,
      method: item?.method ?? 'GET',
      path: item?.path ?? '',
      description: item?.description ?? '',
      responseExample: schemaExample(item?.response ?? null),
      wasDetected: item?.source === 'detected',
    };
  };

  async function save() {
    if (!draft) return;
    const { id, name, baseUrl, authHeader, secret } = draft;
    const saved = await store.run(() => api.saveApiConnection(id, { name, baseUrl, authHeader, secret }), 'Connection saved.');
    if (saved) draft = null;
  }

  async function remove() {
    if (!removing) return;
    const { id } = removing;
    await store.run(() => api.deleteApiConnection(id), 'Connection deleted.');
    removing = null;
  }

  async function saveEndpoint() {
    if (!endpointDraft) return;
    const { connectionId, id, method, path, description, responseExample } = endpointDraft;
    const saved = await store.run(async () => {
      await api.saveApiEndpoint(connectionId, id, { method, path, description, responseExample });
      return true;
    }, 'Endpoint saved.');
    if (saved) endpointDraft = null;
  }

  function removeEndpoint(connectionId: string, id: string) {
    void store.run(() => api.deleteApiEndpoint(connectionId, id), 'Endpoint deleted.');
  }

  const looksLikeUrl = (text: string) => /^https?:\/\/\S+$/i.test(text.trim());

  async function detect() {
    if (!detecting || detecting.searching) return;
    const current = detecting;
    // Una URL pegada donde va el documento se busca como URL.
    const source =
      current.mode === 'url' || looksLikeUrl(current.document)
        ? { url: current.mode === 'url' ? current.url.trim() : current.document.trim() }
        : { document: current.document };
    current.searching = true;
    const result = await store.run(() => api.detectApiEndpoints(current.connectionId, source));
    current.searching = false;
    if (!result) return;
    detecting = null;
    const where = result.url ? ` from ${result.url}` : '';
    const found = `${result.detected} ${result.detected === 1 ? 'endpoint' : 'endpoints'} detected${where}.`;
    store.notify(result.skipped > 0 ? `${found} ${result.skipped} skipped: flows only call GET and POST.` : found);
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>API connections</h1>
      <p>External APIs that your flows can query, such as a product or property catalog. Keys stay here and never appear in a flow.</p>
    </div>
    {#if store.isOwner}
      <button class="btn primary" onclick={() => open()}>Add connection</button>
    {/if}
  </div>

  {#if !canSee}
    <div class="card empty">
      <h2>You don't have permission to view API connections</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else}
    {#if !store.isOwner}
      <p class="notice intro">Only the owner can change API connections.</p>
    {/if}

    {#if connections.length === 0}
      <div class="card empty">
        <h2>No API connections yet</h2>
        <p>Add one to use it in an API call step of a flow.</p>
      </div>
    {:else}
      <div class="connections">
        {#each connections as connection (connection.id)}
          <section class="card connection" aria-label={connection.name}>
            <header>
              <div class="title">
                <h2>{connection.name}</h2>
                <p class="url">{connection.baseUrl}</p>
              </div>
              {#if connection.secretSet && connection.authHeader}
                <span class="badge ok"><span class="dot"></span>{connection.authHeader}</span>
              {:else if connection.authHeader}
                <span class="badge warn">Key missing: {connection.authHeader}</span>
              {:else}
                <span class="badge">No authentication</span>
              {/if}
              {#if store.isOwner}
                <span class="buttons">
                  <button class="btn small" aria-label={`Edit ${connection.name}`} onclick={() => open(connection)}>Edit</button>
                  <button class="btn small ghost" aria-label={`Delete ${connection.name}`} onclick={() => (removing = connection)}>Delete</button>
                </span>
              {/if}
            </header>

            <div class="endpoints-head">
              <h3>Endpoints <span class="hint">{connection.endpoints.length}</span></h3>
              {#if store.isOwner}
                <span class="buttons">
                  <button class="btn small" onclick={() => (detecting = { connectionId: connection.id, mode: 'url', url: connection.baseUrl, document: '', searching: false })}>Detect from OpenAPI</button>
                  <button class="btn small" onclick={() => openEndpoint(connection.id)}>Add endpoint</button>
                </span>
              {/if}
            </div>

            {#if connection.endpoints.length === 0}
              <p class="hint none">No endpoints yet. Detect them from an OpenAPI document or add them yourself.</p>
            {:else}
              <div class="table-wrap">
                <table class="data-table">
                  <thead>
                    <tr>
                      <th scope="col">Endpoint</th>
                      <th scope="col">Returns</th>
                      <th scope="col">Source</th>
                      <th scope="col"><span class="sr">Actions</span></th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each connection.endpoints as endpoint (endpoint.id)}
                      {@const fields = schemaFields(endpoint.response)}
                      <tr>
                        <td class="endpoint">
                          <span class="method">{endpoint.method}</span>
                          <code>{endpoint.path}</code>
                          {#if endpoint.description}<span class="hint block">{endpoint.description}</span>{/if}
                        </td>
                        <td class="returns">
                          {#if fields.length > 0}
                            <details>
                              <summary>{schemaSummary(endpoint.response)}</summary>
                              <ul class="fields">
                                {#each fields as field, index (index)}
                                  <li style={`padding-left: ${field.depth}rem`}><code>{field.name}</code> <span class="hint">{field.type}</span></li>
                                {/each}
                              </ul>
                            </details>
                          {:else if endpoint.response}
                            {schemaSummary(endpoint.response)}
                          {:else}
                            <span class="hint">Not specified</span>
                          {/if}
                        </td>
                        <td>
                          <span class="badge" class:agent={endpoint.source === 'detected' || endpoint.addedBy}>
                            {endpoint.source === 'detected' ? 'Detected' : endpoint.addedBy ? 'Added by AI' : 'Added by you'}
                          </span>
                          {#if endpoint.addedBy}<span class="hint author">{endpoint.addedBy}</span>{/if}
                        </td>
                        <td class="end">
                          {#if store.isOwner}
                            <button class="btn small" aria-label={`Edit ${endpoint.method} ${endpoint.path}`} onclick={() => openEndpoint(connection.id, endpoint)}>Edit</button>
                            <button class="btn small ghost" aria-label={`Delete ${endpoint.method} ${endpoint.path}`} onclick={() => removeEndpoint(connection.id, endpoint.id)}>Delete</button>
                          {/if}
                        </td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </section>
        {/each}
      </div>
    {/if}
  {/if}
</div>

{#if draft}
  <Modal title={draft.id ? 'Edit connection' : 'Add connection'} onclose={() => (draft = null)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={draft.name} autofocus placeholder="Property catalog" />
    </label>
    <label class="field">
      Base URL
      <input bind:value={draft.baseUrl} type="url" spellcheck="false" placeholder="https://api.example.com/v1" />
      <span class="hint">
        Flows can only call paths under this URL.{#if REAL_API}
          For a server on this computer, use host.docker.internal instead of localhost.{/if}
      </span>
    </label>
    <label class="field">
      <span>Authentication header <span class="hint">(optional)</span></span>
      <input bind:value={draft.authHeader} spellcheck="false" placeholder="Authorization" />
    </label>
    {#if draft.authHeader.trim()}
      <label class="field">
        Secret
        <input bind:value={draft.secret} type="password" autocomplete="off" placeholder={draft.secretSet ? 'Saved. Leave empty to keep it.' : 'Bearer abc123'} />
        <span class="hint">The header's full value. It can be replaced but never shown again.</span>
      </label>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (draft = null)}>Cancel</button>
      <button type="submit" class="btn primary" onclick={save}>Save</button>
    {/snippet}
  </Modal>
{/if}

{#if removing}
  <Modal title="Delete connection" onclose={() => (removing = null)}>
    <p>You're about to delete “{removing.name}”, its secret, and its endpoints. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (removing = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

{#if endpointDraft}
  <Modal title={endpointDraft.id ? 'Edit endpoint' : 'Add endpoint'} onclose={() => (endpointDraft = null)}>
    <div class="method-path">
      <label class="field">
        Method
        <Combobox bind:value={endpointDraft.method} options={[{ value: 'GET', label: 'GET' }, { value: 'POST', label: 'POST' }]} />
      </label>
      <label class="field">
        Path
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={endpointDraft.path} autofocus spellcheck="false" placeholder="/properties" />
      </label>
    </div>
    <label class="field">
      <span>Description <span class="hint">(optional)</span></span>
      <input bind:value={endpointDraft.description} />
    </label>
    <label class="field">
      <span>Example response <span class="hint">(optional)</span></span>
      <textarea bind:value={endpointDraft.responseExample} rows="7" spellcheck="false" placeholder={'{ "items": [{ "title": "Apartment" }] }'}></textarea>
      <span class="hint">Paste a JSON response. Botear keeps only its data types, not the values.</span>
    </label>
    {#if endpointDraft.wasDetected}
      <p class="hint">After you edit it, detecting again won't replace this endpoint.</p>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (endpointDraft = null)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!endpointDraft?.path.trim()} onclick={saveEndpoint}>Save</button>
    {/snippet}
  </Modal>
{/if}

{#if detecting}
  <Modal title="Detect from OpenAPI" wide onclose={() => (detecting = null)}>
    <div class="tabs" role="group" aria-label="Where the document comes from">
      <button type="button" aria-pressed={detecting.mode === 'url'} class:on={detecting.mode === 'url'} onclick={() => { if (detecting) detecting.mode = 'url'; }}>From a URL</button>
      <button type="button" aria-pressed={detecting.mode === 'document'} class:on={detecting.mode === 'document'} onclick={() => { if (detecting) detecting.mode = 'document'; }}>Paste the document</button>
    </div>
    {#if detecting.mode === 'url'}
      <label class="field">
        URL of the API or of its OpenAPI document
        <!-- svelte-ignore a11y_autofocus -->
        <input bind:value={detecting.url} type="url" placeholder="https://api.example.com/openapi.json" autofocus spellcheck="false" />
        <span class="hint">
          Botear looks for the document at this URL and at the usual places, like /openapi.json, /swagger.json and /v3/api-docs.
          It reads JSON documents.{#if !REAL_API} The demo only reaches its sample API.{/if}
        </span>
      </label>
    {:else}
      <label class="field">
        OpenAPI document (JSON)
        <!-- svelte-ignore a11y_autofocus -->
        <textarea bind:value={detecting.document} rows="14" autofocus spellcheck="false"></textarea>
      </label>
      <div>
        <button type="button" class="btn small ghost" onclick={() => { if (detecting) detecting.document = DEMO_OPENAPI; }}>Use a sample document</button>
      </div>
    {/if}
    <p class="hint">It replaces the endpoints detected before. Endpoints you added or edited stay as they are.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (detecting = null)}>Cancel</button>
      <button
        type="submit"
        class="btn primary"
        disabled={!detecting || detecting.searching || (detecting.mode === 'url' ? !detecting.url.trim() : !detecting.document.trim())}
        onclick={detect}>{detecting?.searching ? 'Searching…' : 'Detect endpoints'}</button
      >
    {/snippet}
  </Modal>
{/if}

<style>
  .author { display: block; max-width: 10rem; margin-top: 0.2rem; overflow-wrap: anywhere; }
  .intro { margin-bottom: 1rem; }
  .tabs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px; padding: 2px; border-radius: 8px; background: var(--surface-2); }
  .tabs button { padding: 0.35rem 0.5rem; border: 0; border-radius: 6px; background: none; color: var(--text-2); font: 500 0.82rem var(--body); cursor: pointer; }
  .tabs button.on { background: var(--surface); color: var(--text); box-shadow: 0 1px 2px rgb(28 24 54 / 12%); }
  .connections { display: grid; gap: 1.25rem; }
  .connection { overflow: hidden; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; padding: 0.9rem 1rem; border-bottom: 1px solid var(--line); }
  .title { flex: 1 1 14rem; min-width: 0; }
  h2 { font-size: 0.95rem; }
  .url { margin: 0.1rem 0 0; color: var(--text-2); font-size: 0.82rem; overflow-wrap: anywhere; }
  .buttons { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  .endpoints-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 0.75rem 1rem; }
  h3 { font-size: 0.82rem; font-weight: 550; margin: 0; }
  .none { padding: 0 1rem 1rem; margin: 0; }
  .table-wrap { overflow-x: auto; }
  table { min-width: 680px; }
  .method { display: inline-block; font-size: 0.7rem; font-weight: 600; color: var(--text-2); background: var(--surface-2); border: 1px solid var(--line); border-radius: 4px; padding: 0.05rem 0.35rem; margin-right: 0.3rem; }
  code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.82rem; overflow-wrap: anywhere; }
  .block { display: block; margin-top: 0.15rem; }
  .returns { min-width: 11rem; font-size: 0.85rem; }
  summary { cursor: pointer; }
  .fields { list-style: none; margin: 0.4rem 0 0; padding: 0; display: grid; gap: 0.2rem; }
  .end { text-align: right; white-space: nowrap; }
  .method-path { display: grid; grid-template-columns: 6.5rem 1fr; gap: 0.75rem; }
  textarea { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.8rem; font-weight: 400; }
</style>
