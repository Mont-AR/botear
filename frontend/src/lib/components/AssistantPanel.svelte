<script lang="ts">
  import Check from '@lucide/svelte/icons/check';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  import History from '@lucide/svelte/icons/history';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import LoaderCircle from '@lucide/svelte/icons/loader-circle';
  import Sparkles from '@lucide/svelte/icons/sparkles';
  import X from '@lucide/svelte/icons/x';
  import { tick } from 'svelte';
  import { assistant } from '../assistant/session.svelte';
  import { router } from '../router.svelte';
  import { store } from '../store.svelte';

  let input = $state('');
  let thread = $state<HTMLDivElement>();
  let keys = $state<Record<number, string>>({});
  let savingKey = $state<number | null>(null);
  let showChats = $state(false);

  const connections = $derived(store.data.aiConnections);
  const onFlow = $derived(router.segments[0] === 'flows' && !!router.segments[1]);
  // "Try again" solo en un error que es lo último de la charla.
  const lastError = $derived.by(() => {
    const last = assistant.entries[assistant.entries.length - 1];
    return last?.kind === 'error' ? last.id : null;
  });

  const greeting = $derived.by(() => {
    if (store.data.apiConnections.length === 0) {
      return "Hi! I can set up Botear for you. A good place to start: connect the API your business uses (I only need its URL), and I'll build a flow with it.";
    }
    if (store.data.flows.length === 0) {
      return `Hi! I can build your first flow with “${store.data.apiConnections[0].name}”. Tell me what your customers usually ask.`;
    }
    return "Hi! Tell me what you want to do and I'll do it in Botear: create or change flows, connect APIs or set up bots.";
  });

  const suggestions = $derived([
    ...(store.data.apiConnections.length === 0 ? [{ label: 'Connect my API', text: 'I want to connect the API my business uses.' }] : []),
    { label: 'Create a flow', text: 'Help me create a flow for my customers.' },
    ...(onFlow ? [{ label: 'Improve this flow', text: 'Look at this flow, test it and tell me what you would improve.' }] : []),
  ]);

  $effect(() => {
    void assistant.entries.length;
    void assistant.running;
    void assistant.approval;
    void tick().then(() => thread?.scrollTo({ top: thread.scrollHeight }));
  });

  function send(text = input) {
    if (!assistant.send(text)) return;
    showChats = false;
    if (text === input) input = '';
  }

  function resume(chatId: string) {
    assistant.resume(chatId);
    showChats = false;
  }

  const when = (at: number) => new Date(at).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
  const connectionName = (id: string) => connections.find((item) => item.id === id)?.name;

  function onkeydown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
      event.preventDefault();
      send();
    }
  }

  const hostOf = (url: string) => {
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  };

  async function saveKey(entryId: number) {
    savingKey = entryId;
    try {
      if (await assistant.saveKey(entryId, keys[entryId] ?? '')) delete keys[entryId];
    } finally {
      savingKey = null;
    }
  }
</script>

<section class="assistant" aria-label="AI assistant">
  <header>
    <h2><Sparkles size={16} />Assistant</h2>
    {#if connections.length > 1}
      <select
        aria-label="AI connection"
        value={assistant.connectionId}
        disabled={assistant.running}
        onchange={(event) => assistant.useConnection(event.currentTarget.value)}
      >
        {#each connections as connection (connection.id)}
          <option value={connection.id}>{connection.name}</option>
        {/each}
      </select>
    {/if}
    {#if assistant.chats.length > 0}
      <button
        class="btn small ghost icon"
        aria-label="Previous chats"
        title="Previous chats"
        aria-expanded={showChats}
        disabled={assistant.running}
        onclick={() => (showChats = !showChats)}><History size={16} /></button>
    {/if}
    <button class="btn small ghost" disabled={assistant.running || !assistant.started} onclick={() => { assistant.reset(); showChats = false; }}>New chat</button>
    <button class="btn small ghost icon" aria-label="Hide the assistant" title="Hide. I keep working." onclick={() => assistant.toggle()}><X size={16} /></button>
  </header>

  {#if showChats && !assistant.running && assistant.chats.length > 0}
    <div class="thread">
      <h3>Previous chats</h3>
      <ul class="chats">
        {#each assistant.chats as chat (chat.id)}
          <li>
            <button onclick={() => resume(chat.id)}>
              <span class="title">{chat.title}</span>
              <span class="hint">{when(chat.at)}{#if connectionName(chat.connectionId)}{' · '}{connectionName(chat.connectionId)}{/if}</span>
            </button>
          </li>
        {/each}
      </ul>
      <p class="hint">Kept in this tab until you close it or sign out.</p>
      <button class="btn small back" onclick={() => (showChats = false)}>Back to the chat</button>
    </div>
  {:else}
  <div class="thread" bind:this={thread} aria-live="polite">
    {#if !assistant.started}
      <p class="bubble from-assistant">{greeting}</p>
      <div class="suggestions">
        {#each suggestions as item (item.label)}
          <button class="btn small" onclick={() => send(item.text)}>{item.label}</button>
        {/each}
      </div>
      <p class="hint">You can hide this panel while I work and keep using Botear. I can't delete anything, and keys never go through this chat.</p>
    {/if}

    {#each assistant.entries as entry (entry.id)}
      {#if entry.kind === 'user'}
        <p class="bubble from-user">{entry.text}</p>
      {:else if entry.kind === 'assistant'}
        <p class="bubble from-assistant">{entry.text}</p>
      {:else if entry.kind === 'step'}
        <p class="step" class:failed={entry.failed}>{#if entry.failed}<X size={13} />{:else}<Check size={13} />{/if}{entry.text}</p>
      {:else if entry.kind === 'notice'}
        <p class="notice">{entry.text}</p>
      {:else if entry.kind === 'error'}
        <div class="error" role="alert">
          <span>{entry.text}</span>
          {#if entry.id === lastError && !assistant.running}<button class="btn small" onclick={() => assistant.retry()}>Try again</button>{/if}
        </div>
      {:else if entry.kind === 'card'}
        {@const card = entry.card}
        {#if card.kind === 'link'}
          <a class="btn small card-link" href={card.href}><ExternalLink size={14} />{card.label}</a>
        {:else if entry.done}
          <p class="step"><KeyRound size={13} />Key saved for “{card.name}”.</p>
        {:else}
          {@const target = store.data.apiConnections.find((item) => item.id === card.connectionId)}
          <form class="key" onsubmit={(event) => { event.preventDefault(); void saveKey(entry.id); }}>
            <label for={`key-${entry.id}`}><KeyRound size={14} />Key for “{card.name}”</label>
            <p class="hint">
              It goes only to <strong>{target ? hostOf(target.baseUrl) : 'this connection'}</strong>, in the {target?.authHeader || card.header} header. It's saved encrypted in Botear and the assistant never sees it.
            </p>
            <div class="row">
              <input id={`key-${entry.id}`} type="password" autocomplete="off" spellcheck="false" bind:value={keys[entry.id]} />
              <button class="btn small primary" disabled={!keys[entry.id]?.trim() || savingKey === entry.id}>Save</button>
            </div>
          </form>
        {/if}
      {/if}
    {/each}

    {#if assistant.approval}
      <div class="approval" role="alertdialog" aria-label="The assistant needs your OK">
        <p>{assistant.approval.summary}</p>
        <div class="row">
          <button class="btn small primary" onclick={() => assistant.answer(true)}>Allow</button>
          <button class="btn small" onclick={() => assistant.answer(false)}>Don't allow</button>
        </div>
      </div>
    {:else if assistant.running}
      <p class="working"><LoaderCircle size={14} class="spin" />Working…</p>
    {/if}
  </div>
  {/if}

  <form class="compose" onsubmit={(event) => { event.preventDefault(); send(); }}>
    {#if assistant.tooLong}
      <p class="hint">This chat is too long. Start a new chat to keep going.</p>
    {/if}
    <textarea
      bind:value={input}
      rows="2"
      placeholder={assistant.running ? 'Working… you can keep using Botear.' : 'Ask the assistant…'}
      aria-label="Message for the assistant"
      disabled={assistant.tooLong}
      {onkeydown}
    ></textarea>
    {#if assistant.running}
      <button type="button" class="btn small" onclick={() => assistant.stop()}>Stop</button>
    {:else}
      <button class="btn small primary" disabled={!input.trim() || assistant.tooLong}>Send</button>
    {/if}
  </form>
</section>

<style>
  .assistant {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr) auto;
    min-height: 0;
    height: 100%;
    background: var(--surface);
    border-left: 1px solid var(--line);
  }
  header { display: flex; align-items: center; gap: 0.35rem; min-height: 52px; padding: 0.5rem 0.6rem 0.5rem 0.9rem; border-bottom: 1px solid var(--line); }
  h2 { display: flex; align-items: center; gap: 0.45rem; margin: 0 auto 0 0; font-size: 0.9rem; font-weight: 600; }
  h2 :global(svg) { color: var(--accent); }
  header select { max-width: 9rem; font-size: 0.8rem; padding: 0.25rem 0.35rem; }
  .icon { padding: 0.32rem; }
  .thread { display: flex; flex-direction: column; gap: 0.5rem; padding: 0.9rem; overflow-y: auto; }
  .bubble { margin: 0; padding: 0.55rem 0.75rem; border-radius: 10px; font-size: 0.875rem; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; max-width: 92%; }
  .from-assistant { background: var(--surface-2); align-self: flex-start; }
  .from-user { background: var(--bubble-out); align-self: flex-end; }
  h3 { margin: 0; font-size: 0.85rem; font-weight: 600; }
  .chats { display: grid; gap: 0.35rem; margin: 0; padding: 0; list-style: none; }
  .chats button { display: grid; gap: 0.15rem; width: 100%; padding: 0.55rem 0.7rem; border: 1px solid var(--line); border-radius: 10px; background: var(--surface); color: inherit; font: inherit; text-align: left; cursor: pointer; }
  .chats button:hover { background: var(--surface-2); }
  .chats .title { font-size: 0.875rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .back { align-self: flex-start; }
  .suggestions { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  .step { display: flex; align-items: center; gap: 0.4rem; margin: 0; font-size: 0.78rem; color: var(--text-2); }
  .step :global(svg) { flex: none; color: var(--accent-text); }
  .step.failed :global(svg) { color: var(--danger); }
  .notice { margin: 0; font-size: 0.78rem; color: var(--text-3); text-align: center; }
  .error { display: grid; gap: 0.4rem; justify-items: start; padding: 0.55rem 0.75rem; border-radius: 10px; background: var(--danger-soft); color: var(--danger); font-size: 0.83rem; }
  .card-link { align-self: flex-start; gap: 0.35rem; text-decoration: none; }
  .key, .approval { display: grid; gap: 0.45rem; padding: 0.7rem; border: 1px solid var(--line-control); border-radius: 10px; background: var(--surface); }
  .key label { display: flex; align-items: center; gap: 0.4rem; font-size: 0.83rem; font-weight: 550; }
  .key .hint { margin: 0; }
  .approval { border-color: var(--warn); background: var(--warn-soft); }
  .approval p { margin: 0; font-size: 0.85rem; color: var(--warn-text); }
  .row { display: flex; gap: 0.4rem; align-items: center; }
  .row input { flex: 1; min-width: 0; }
  .working { display: flex; align-items: center; gap: 0.4rem; margin: 0; font-size: 0.8rem; color: var(--text-2); }
  .working :global(.spin) { animation: spin 1s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  .compose { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0.4rem; align-items: end; padding: 0.6rem; border-top: 1px solid var(--line); }
  .compose .hint { grid-column: 1 / -1; margin: 0; }
  .compose textarea { resize: none; font: inherit; font-size: 0.875rem; }
  @media (prefers-reduced-motion: reduce) { .working :global(.spin) { animation: none; } }
</style>
