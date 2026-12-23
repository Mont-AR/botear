<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import Combobox from '../lib/components/Combobox.svelte';
  import { router } from '../lib/router.svelte';
  import { REAL_API } from '../lib/config';
  import { CONNECTION_LABELS, SERVICES } from '../lib/services';
  import { store } from '../lib/store.svelte';

  let { botId }: { botId: string } = $props();

  const bot = $derived(store.data.bots.find((item) => item.id === botId) ?? null);
  const service = $derived(bot ? SERVICES[bot.service] : null);
  const flows = $derived(store.data.flowOptions);
  const canEdit = $derived(store.can('bots.edit'));
  const canDelete = $derived(store.can('bots.delete'));

  // Copias que se editan. Los secretos arrancan vacíos porque la API nunca los devuelve.
  let name = $state(untrack(() => bot?.name ?? ''));
  let flowId = $state(untrack(() => bot?.flowId ?? ''));
  let values = $state<Record<string, string>>(untrack(() => ({ ...bot?.connection.values })));
  let secrets = $state<Record<string, string>>({});
  let confirmingDelete = $state(false);

  const generalDirty = $derived(!!bot && (name !== bot.name || flowId !== bot.flowId));
  const connectionDirty = $derived(
    !!bot &&
      !!service &&
      service.fields.some((field) =>
        field.secret ? !!secrets[field.id]?.trim() : (values[field.id] ?? '') !== (bot.connection.values[field.id] ?? ''),
      ),
  );
  const webhookUrl = $derived(bot?.connection.webhookUrl || (service ? `${location.origin}${service.webhookPath(botId)}` : ''));
  const isLocal = $derived(!!webhookUrl && ['localhost', '127.0.0.1'].includes(new URL(webhookUrl).hostname));
  const connection = $derived(bot ? CONNECTION_LABELS[bot.connection.status] : null);
  const receivingLabel = $derived.by(() => {
    const mode = bot?.connection.mode;
    if (bot?.connection.status !== 'connected') return 'Test the connection first';
    return mode === 'webhook' ? 'Webhook (public HTTPS address)' : 'Checking every few seconds';
  });

  async function saveGeneral() {
    await store.run(() => api.updateBot(botId, { name, flowId }), 'Bot settings saved.');
  }

  async function saveConnection() {
    const saved = await store.run(
      async () => {
        await api.saveBotConnection(botId, { values: { ...values }, secrets: { ...secrets } });
        return true;
      },
      'Connection details saved.',
    );
    if (saved) secrets = {};
  }

  function testConnection() {
    void store.run(
      () => api.testBotConnection(botId),
      REAL_API ? `Connected to ${service?.provider}.` : `Demo: connection marked as working. No request was sent to ${service?.provider}.`,
    );
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      store.notify('Copied.');
    } catch {
      store.notify("Couldn't copy. Select the text and copy it manually.", 'error');
    }
  }

  async function removeBot() {
    const removed = await store.run(async () => {
      await api.deleteBot(botId);
      return true;
    }, 'Bot deleted.');
    confirmingDelete = false;
    if (removed) router.go('/bots');
  }
</script>

<div class="page">
  {#if !store.can('bots.view')}
    <div class="card empty">
      <h2>You don't have permission to view bots</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else if !bot || !service || !connection}
    <div class="card empty">
      <h2>We couldn't find this bot</h2>
      <a class="btn" href="#/bots">Go to bots</a>
    </div>
  {:else}
    <div class="page-head">
      <div>
        <h1>Bot settings</h1>
        <p>{bot.name} · {service.label}</p>
      </div>
    </div>

    {#if !canEdit}
      <p class="notice intro">You can view these settings, but you don't have permission to edit them.</p>
    {/if}

    <section class="section">
      <div class="section-head"><h2>General</h2></div>
      <div class="card">
        <label class="row">
          <span class="row-text">Name</span>
          <span class="row-control"><input bind:value={name} disabled={!canEdit} /></span>
        </label>
        <label class="row">
          <span class="row-text">Flow</span>
          <span class="row-control">
            <Combobox bind:value={flowId} disabled={!canEdit} options={flows.map((flow) => ({ value: flow.id, label: flow.name }))} />
          </span>
        </label>
        <label class="row">
          <span class="row-text">Service<span class="hint">You can't change it after you create the bot.</span></span>
          <span class="row-control"><input value={service.label} disabled /></span>
        </label>
        {#if canEdit}
          <div class="row-actions">
            <button class="btn primary" disabled={!generalDirty || !name.trim()} onclick={saveGeneral}>Save</button>
          </div>
        {/if}
      </div>
    </section>

    <section class="section">
      <div class="section-head">
        <h2>{service.provider} connection</h2>
        <span class="badge {connection.tone}"><span class="dot"></span>{connection.label}</span>
        <p class="hint">{service.setupHelp}</p>
      </div>
      {#if !REAL_API}
        <p class="notice warn demo-note">Demo: nothing connects to {service.provider}, and secrets aren't stored. Don't enter real credentials here.</p>
      {/if}
      <div class="card">
        {#each service.fields as field (field.id)}
          <label class="row">
            <span class="row-text">
              <span>{field.label}{#if field.required}<span class="hint required">(required)</span>{/if}</span>
              <span class="hint">{field.help}</span>
            </span>
            <span class="row-control">
              {#if field.secret}
                <input
                  type="password"
                  autocomplete="new-password"
                  bind:value={secrets[field.id]}
                  disabled={!canEdit}
                  placeholder={bot.connection.secretsSet.includes(field.id) ? 'Saved. Enter a new value to replace it.' : ''}
                />
              {:else}
                <input bind:value={values[field.id]} disabled={!canEdit} autocomplete="off" />
              {/if}
            </span>
          </label>
        {/each}
        <div class="row">
          <span class="row-text">
            <span id="address-label">{service.addressLabel}</span>
            <span class="hint">{service.addressHelp}</span>
          </span>
          <span class="row-control">
            <input value={bot.connection.address ?? 'Not read yet'} readonly aria-labelledby="address-label" />
          </span>
        </div>
        {#if canEdit}
          <div class="row-actions">
            <button class="btn" disabled={connectionDirty || bot.connection.status === 'not_configured'} onclick={testConnection}>Test connection</button>
            <button class="btn primary" disabled={!connectionDirty} onclick={saveConnection}>Save connection</button>
          </div>
        {/if}
      </div>
    </section>

    {#if service.webhookAuto}
      <section class="section">
        <div class="section-head"><h2>Receiving messages</h2><p class="hint">{service.webhookHelp}</p></div>
        <div class="card">
          <div class="row">
            <span class="row-text" id="mode-label">How messages arrive</span>
            <span class="row-control">
              <input value={receivingLabel} readonly aria-labelledby="mode-label" />
            </span>
          </div>
        </div>
      </section>
    {:else}
    <section class="section">
      <div class="section-head"><h2>Webhook</h2><p class="hint">{service.webhookHelp}</p></div>
      <div class="card">
        <div class="row">
          <span class="row-text" id="webhook-label">Webhook URL</span>
          <span class="row-control">
            <input value={webhookUrl} readonly aria-labelledby="webhook-label" />
            <button type="button" class="btn" onclick={() => copy(webhookUrl)}>Copy</button>
          </span>
        </div>
        <div class="row">
          <span class="row-text" id="token-label">{service.webhookTokenLabel}</span>
          <span class="row-control">
            <input value={bot.connection.webhookToken} readonly aria-labelledby="token-label" />
            <button type="button" class="btn" onclick={() => copy(bot.connection.webhookToken)}>Copy</button>
          </span>
        </div>
      </div>
      {#if isLocal}
        <p class="notice warn after">{service.provider} can't reach localhost. Publish this instance or use a tunnel, and set its public HTTPS address in <code>BOTEAR_PUBLIC_URL</code>.</p>
      {/if}
    </section>
    {/if}

    {#if canDelete}
      <section class="section">
        <div class="section-head"><h2>Delete bot</h2></div>
        <div class="card row">
          <span class="row-text"><span>Delete this bot</span><span class="hint">This also deletes all its conversations.</span></span>
          <span class="row-control end"><button class="btn danger" onclick={() => (confirmingDelete = true)}>Delete bot</button></span>
        </div>
      </section>
    {/if}
  {/if}
</div>

{#if confirmingDelete && bot}
  <Modal title="Delete bot" onclose={() => (confirmingDelete = false)}>
    <p>You're about to delete “{bot.name}” and all its conversations. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (confirmingDelete = false)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={removeBot}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .intro { margin-bottom: 1.25rem; }
  .required { margin-left: 0.3rem; }
  .demo-note { margin-bottom: 0.6rem; }
  .after { margin-top: 0.6rem; }
  .end { justify-content: flex-end; }
</style>
