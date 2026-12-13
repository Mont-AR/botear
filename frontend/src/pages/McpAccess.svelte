<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import Combobox from '../lib/components/Combobox.svelte';
  import Modal from '../lib/components/Modal.svelte';
  import { REAL_API } from '../lib/config';
  import { mcpClients, mcpUrl, TOKEN_DAYS } from '../lib/mcpSetup';
  import { store } from '../lib/store.svelte';
  import type { ApiToken } from '../lib/types';

  const url = mcpUrl(location.origin);

  let tokens = $state<ApiToken[] | null>(null);
  let creating = $state<{ name: string; days: string } | null>(null);
  let created = $state<{ token: ApiToken; value: string } | null>(null);
  let removing = $state<ApiToken | null>(null);
  let clientId = $state('claude-code');

  const clients = $derived(mcpClients(url, created?.value));
  const client = $derived(clients.find((item) => item.id === clientId) ?? clients[0]);

  async function load() {
    const result = await store.run(() => api.listTokens());
    tokens = result?.tokens ?? [];
  }
  onMount(load);

  const date = (value: string) => new Date(value).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

  function used(token: ApiToken): string {
    return token.lastUsedAt ? `last used ${date(token.lastUsedAt)}` : 'never used';
  }

  function expires(token: ApiToken): string {
    if (!token.expiresAt) return 'never expires';
    return new Date(token.expiresAt) < new Date() ? `expired ${date(token.expiresAt)}` : `expires ${date(token.expiresAt)}`;
  }

  async function create() {
    if (!creating) return;
    const result = await store.run(() => api.createToken({ name: creating!.name, expiresInDays: Number(creating!.days) }));
    if (!result) return;
    creating = null;
    created = result;
    await load();
  }

  async function remove() {
    if (!removing) return;
    const token = removing;
    removing = null;
    await store.run(() => api.deleteToken(token.id), 'Token deleted. Tools that used it can no longer connect.');
    await load();
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      store.notify('Copied.');
    } catch {
      store.notify("Couldn't copy. Select the text and copy it manually.", 'error');
    }
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>MCP access</h1>
      <p>Use Botear from Claude, ChatGPT, Gemini and other AI tools. They connect with a token and can create, edit, test, import and export your flows and manage your bots.</p>
    </div>
    <button class="btn primary" onclick={() => (creating = { name: '', days: '90' })}>Create token</button>
  </div>

  {#if !REAL_API}
    <p class="card note">This demo has no MCP server. Install Botear to connect your AI tools.</p>
  {/if}

  <section class="section">
    <div class="section-head"><h2>Server</h2></div>
    <div class="card">
      <div class="row">
        <span class="row-text">MCP server URL<span class="hint">Streamable HTTP. Send the token as <code>Authorization: Bearer</code>.</span></span>
        <span class="row-control url">
          <code>{url}</code>
          <button class="btn small" onclick={() => copy(url)}>Copy</button>
        </span>
      </div>
      <p class="hint pad">
        The tool has to reach this address. With Botear on your computer, that works for tools that run there too, like Claude Code, Gemini CLI, Codex or Cursor. ChatGPT and Claude on the web need a public HTTPS address.
      </p>
    </div>
  </section>

  <section class="section">
    <div class="section-head"><h2>Tokens</h2></div>
    {#if tokens === null}
      <p class="hint">Loading…</p>
    {:else if tokens.length === 0}
      <div class="card empty">
        <h2>No tokens yet</h2>
        <p>Create one for each tool you connect, so you can remove one without touching the others.</p>
      </div>
    {:else}
      <div class="card">
        {#each tokens as token (token.id)}
          <div class="row">
            <span class="row-text">
              {token.name}
              <span class="hint"><code>{token.prefix}…</code> · created {date(token.createdAt)} · {used(token)} · {expires(token)}</span>
            </span>
            <span class="row-control">
              <button class="btn small ghost" aria-label={`Delete ${token.name}`} onclick={() => (removing = token)}>Delete</button>
            </span>
          </div>
        {/each}
      </div>
    {/if}
    <p class="hint">A token acts as you: anyone who has it can change your flows and bots. Keep it like a password.</p>
  </section>

  <section class="section">
    <div class="section-head"><h2>Connect a tool</h2></div>
    <div class="card setup">
      <div class="tabs" role="tablist">
        {#each clients as item (item.id)}
          <button role="tab" class="btn small" class:primary={item.id === clientId} aria-selected={item.id === clientId} onclick={() => (clientId = item.id)}>
            {item.name}
          </button>
        {/each}
      </div>
      <p class="hint">{client.where}{created ? '' : ' Replace the marker with your token.'}</p>
      <pre>{client.text}</pre>
      <div class="row-actions"><button class="btn small" onclick={() => copy(client.text)}>Copy</button></div>
    </div>
  </section>
</div>

{#if creating}
  <Modal title="Create token" onclose={() => (creating = null)}>
    <label class="field">
      Name
      <input bind:value={creating.name} maxlength="60" placeholder="Claude Code on my laptop" />
    </label>
    <label class="field">
      Expires
      <Combobox bind:value={creating.days} options={TOKEN_DAYS} />
    </label>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (creating = null)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!creating!.name.trim()} onclick={create}>Create</button>
    {/snippet}
  </Modal>
{/if}

{#if created}
  <Modal title="Copy your token" wide onclose={() => (created = null)}>
    <p>This is the only time you'll see “{created.token.name}”. Copy it now, or create a new one later.</p>
    <div class="url">
      <code class="secret">{created.value}</code>
      <button type="button" class="btn small" onclick={() => copy(created!.value)}>Copy</button>
    </div>
    <p class="hint">{client.name}: {client.where}</p>
    <pre>{client.text}</pre>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => copy(client.text)}>Copy for {client.name}</button>
      <button type="submit" class="btn primary" onclick={() => (created = null)}>Done</button>
    {/snippet}
  </Modal>
{/if}

{#if removing}
  <Modal title="Delete token" onclose={() => (removing = null)}>
    <p>Tools that use “{removing.name}” will stop connecting to Botear. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (removing = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .note { padding: 0.8rem 1rem; }
  .pad { padding: 0 1rem 0.9rem; margin: 0; }
  .url { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
  .url code { overflow-wrap: anywhere; }
  .secret { padding: 0.4rem 0.6rem; border: 1px solid var(--line); border-radius: 6px; }
  .setup { padding: 1rem; display: grid; gap: 0.7rem; }
  .tabs { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  pre {
    margin: 0;
    padding: 0.8rem;
    border: 1px solid var(--line);
    border-radius: 8px;
    overflow-x: auto;
    font-size: 0.8rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
