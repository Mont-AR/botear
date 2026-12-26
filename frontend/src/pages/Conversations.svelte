<script lang="ts">
  import { tick } from 'svelte';
  import { onDestroy } from 'svelte';
  import { api } from '../lib/api';
  import { REAL_API } from '../lib/config';
  import Combobox from '../lib/components/Combobox.svelte';
  import Modal from '../lib/components/Modal.svelte';
  import MoreMenu from '../lib/components/MoreMenu.svelte';
  import { router } from '../lib/router.svelte';
  import { store } from '../lib/store.svelte';
  import { SERVICES } from '../lib/services';
  import type { Conversation, ConversationHandler, Message } from '../lib/types';

  let { botId, conversationId }: { botId: string; conversationId?: string } = $props();

  // Lo escrito es de cada conversación: al cambiar de contacto no va a parar a otro.
  let drafts = $state<Record<string, string>>({});
  let inbounds = $state<Record<string, string>>({});
  /** Conversaciones con una respuesta saliendo: otro envío la mandaría dos veces. */
  let sending = $state<Record<string, boolean>>({});
  let thread = $state<HTMLDivElement>();
  let confirmingDelete = $state(false);
  // Por quién atiende, por asesor y por contacto.
  let handlerFilter = $state<'all' | ConversationHandler>('all');
  let agentFilter = $state('all');
  let search = $state('');

  const org = $derived(store.data);
  const lastMessage = (id: string) =>
    org?.messages.filter((message) => message.conversationId === id).sort((a, b) => b.createdAt - a.createdAt)[0];
  const allConversations = $derived(
    (org?.conversations ?? []).filter((item) => item.botId === botId).sort(
      (a, b) => (lastMessage(b.id)?.createdAt ?? Infinity) - (lastMessage(a.id)?.createdAt ?? Infinity),
    ),
  );
  const matchesAgent = (item: Conversation) =>
    agentFilter === 'all' || (agentFilter === 'unassigned' ? !item.assignedTo : item.assignedTo === agentFilter);
  const matchesSearch = (item: Conversation) => {
    const query = search.trim().toLowerCase();
    if (!query) return true;
    const digits = query.replace(/\D/g, '');
    return item.contactName.toLowerCase().includes(query) || (digits !== '' && item.contact.includes(digits));
  };
  // Las pestañas cuentan según los otros filtros, para que el número coincida con lo que se ve al elegirla.
  const filtered = $derived(allConversations.filter((item) => matchesAgent(item) && matchesSearch(item)));
  const conversations = $derived(filtered.filter((item) => handlerFilter === 'all' || item.handledBy === handlerFilter));
  const tabs: { id: 'all' | ConversationHandler; label: string }[] = $derived([
    { id: 'all', label: 'All' },
    { id: 'waiting', label: 'Waiting' },
    { id: 'agent', label: store.hasTeam ? 'Agent' : 'You' },
    { id: 'bot', label: 'Bot' },
  ]);
  const countFor = (id: 'all' | ConversationHandler) =>
    id === 'all' ? filtered.length : filtered.filter((item) => item.handledBy === id).length;
  // La conversación abierta sigue abierta aunque los filtros la oculten de la lista.
  const current = $derived(allConversations.find((item) => item.id === conversationId) ?? null);
  const bot = $derived(org?.bots.find((item) => item.id === botId) ?? null);
  const service = $derived(bot ? SERVICES[bot.service] : null);
  const messages = $derived(
    current
      ? (org?.messages ?? [])
          .filter((message) => message.conversationId === current.id)
          .sort((a, b) => a.createdAt - b.createdAt)
      : [],
  );
  const canView = $derived(store.canOnBot('conversations.view', botId));
  // Los permisos son por bot.
  const canReply = $derived(store.canOnBot('conversations.create', botId));
  const canManage = $derived(store.canOnBot('conversations.edit', botId));
  const canDelete = $derived(store.canOnBot('conversations.delete', botId));
  const botPaused = $derived(bot?.status === 'paused');
  const agents = $derived(store.agentsFor(botId));
  const agentName = (id: string | null) =>
    id ? (org?.members.find((user) => user.id === id)?.name ?? 'Former member') : 'Unassigned';
  const outsideWindow = $derived(
    !!current &&
      !!service?.replyWindowMs &&
      (current.lastInboundAt === null || Date.now() - current.lastInboundAt > service.replyWindowMs),
  );

  // Con la API real, los mensajes llegan de afuera: se vuelve a leer cada pocos segundos.
  const poll = REAL_API
    ? setInterval(() => {
        if (!document.hidden) void store.refreshQuietly();
      }, 4000)
    : undefined;
  onDestroy(() => clearInterval(poll));

  // Cada refresco rearma `messages`: el id del último solo cambia cuando hay uno nuevo.
  const lastMessageId = $derived(messages.at(-1)?.id);
  let shownConversation: string | undefined;
  let atBottom = true;

  function trackScroll() {
    if (thread) atBottom = thread.scrollHeight - thread.scrollTop - thread.clientHeight < 40;
  }

  async function scrollToBottom() {
    atBottom = true;
    await tick();
    thread?.scrollTo({ top: thread.scrollHeight });
  }

  // Un mensaje nuevo no mueve a quien está leyendo más arriba.
  $effect(() => {
    void lastMessageId;
    const opened = conversationId !== shownConversation;
    shownConversation = conversationId;
    if (opened || atBottom) void scrollToBottom();
  });

  const time = (value: number) =>
    new Intl.DateTimeFormat('en-US', {
      month: 'short',
      day: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
      timeZone: org?.organization.timeZone,
    }).format(value);

  const stateOf = (conversation: Conversation) => {
    if (conversation.handledBy === 'waiting') return { label: store.hasTeam ? 'Waiting for agent' : 'Waiting for you', tone: 'warn' };
    if (conversation.handledBy === 'agent') return { label: store.hasTeam ? 'With agent' : 'With you', tone: 'agent' };
    if (bot?.status === 'paused') return { label: 'Bot paused', tone: 'warn' };
    return { label: 'With bot', tone: '' };
  };

  const authorLabel = (message: Message) => {
    if (message.author.kind === 'bot') return 'Bot';
    if (message.author.kind === 'human') return message.author.name;
    return current?.contactName ?? 'Contact';
  };

  const preview = (id: string) => lastMessage(id)?.body.split('\n')[0] ?? 'No messages yet';

  function assign(value: string) {
    if (!current) return;
    const id = current.id;
    void store.run(() => api.assignConversation(id, value || null), value ? `Assigned to ${agentName(value)}.` : 'Conversation unassigned.');
  }

  async function takeOver() {
    if (!current) return;
    const id = current.id;
    await store.run(() => api.takeOverConversation(id));
  }

  async function handBack() {
    if (!current) return;
    const id = current.id;
    await store.run(() => api.handBackConversation(id));
  }

  async function removeConversation() {
    if (!current) return;
    const id = current.id;
    await store.run(() => api.deleteConversation(id), 'Conversation deleted.');
    confirmingDelete = false;
    router.go(`/bots/${botId}/conversations`);
  }

  async function sendReply(event: SubmitEvent) {
    event.preventDefault();
    if (!current || sending[current.id]) return;
    const id = current.id;
    const body = drafts[id] ?? '';
    if (!body.trim()) return;
    sending[id] = true;
    try {
      const sent = await store.run(() => api.reply(id, body));
      if (!sent) return;
      // Lo que se siguió escribiendo mientras salía queda.
      if (drafts[id] === body) drafts[id] = '';
      if (conversationId === id) void scrollToBottom();
    } finally {
      sending[id] = false;
    }
  }

  async function sendInbound(event: SubmitEvent) {
    event.preventDefault();
    const id = current?.id;
    const body = id ? (inbounds[id] ?? '') : '';
    if (!id || !body.trim()) return;
    inbounds[id] = '';
    await store.run(() => api.demo.inbound(id, body));
  }

  async function newContact() {
    const created = await store.run(() => api.demo.newContact(botId));
    if (created) router.go(`/bots/${botId}/conversations/${created.id}`);
  }
</script>

{#if !canView}
  <div class="page">
    <div class="card empty">
      <h2>You don't have permission to view conversations</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  </div>
{:else if !bot}
  <div class="page">
    <div class="card empty">
      <h2>We couldn't find this bot</h2>
      <a class="btn" href="#/bots">Go to bots</a>
    </div>
  </div>
{:else}
  <div class="inbox" class:open={!!current}>
    <section class="list">
      <div class="list-head">
        <div>
          <h1>Conversations</h1>
          <p class="hint">{bot.name} · {service?.shortLabel}</p>
        </div>
        {#if !REAL_API}
          <button class="btn small" onclick={newContact}>+ Test contact</button>
        {/if}
      </div>
      <div class="filters">
        <div class="tabs" role="group" aria-label="Filter by who is handling">
          {#each tabs as tab (tab.id)}
            <button aria-pressed={handlerFilter === tab.id} class:on={handlerFilter === tab.id} onclick={() => (handlerFilter = tab.id)}>
              {tab.label} <span>{countFor(tab.id)}</span>
            </button>
          {/each}
        </div>
        <div class="filter-row" class:alone={!store.hasTeam}>
          <input bind:value={search} type="search" placeholder="Search contact" aria-label="Search contact" />
          {#if store.hasTeam}
            <Combobox
              bind:value={agentFilter}
              ariaLabel="Filter by agent"
              options={[
                { value: 'all', label: 'All agents' },
                { value: 'unassigned', label: 'Unassigned' },
                ...agents.map((agent) => ({ value: agent.id, label: agent.name })),
              ]}
            />
          {/if}
        </div>
      </div>
      <ul>
        {#each conversations as conversation (conversation.id)}
          {@const state = stateOf(conversation)}
          <li>
            <a href={`#/bots/${botId}/conversations/${conversation.id}`} class:on={conversation.id === conversationId}>
              <span class="item-head">
                <span class="contact">{conversation.contactName}</span>
                <span class="badge {state.tone}">{state.label}</span>
              </span>
              <span class="preview">{preview(conversation.id)}</span>
              <!-- Las que atiende el bot no necesitan asesor: no se marca "Unassigned". -->
              {#if store.hasTeam && (conversation.handledBy !== 'bot' || conversation.assignedTo)}
                <span class="assignee" class:unassigned={!conversation.assignedTo}>{agentName(conversation.assignedTo)}</span>
              {/if}
            </a>
          </li>
        {:else}
          <li class="hint none-yet">
            {allConversations.length === 0 ? 'No conversations yet. Add a test contact to try the bot.' : 'No conversations match these filters.'}
          </li>
        {/each}
        {#if org.hiddenConversations}
          <li class="hint none-yet">Showing the latest conversations and the ones a person is handling. {org.hiddenConversations} older ones aren't listed.</li>
        {/if}
      </ul>
    </section>

    <section class="chat">
      {#if current}
        <header>
          <a class="back" href={`#/bots/${botId}/conversations`} aria-label="Back to the list">←</a>
          <div class="who">
            <h2>{current.contactName}</h2>
            <p>{bot.service === 'whatsapp' && /^\d+$/.test(current.contact) ? `+${current.contact}` : current.contact} · {bot.name}</p>
          </div>
          <span class="badge {stateOf(current).tone} head-state">{stateOf(current).label}</span>
          {#if canManage}
            {#if store.hasTeam}
              <span class="assign">
                <Combobox
                  value={current.assignedTo ?? ''}
                  ariaLabel="Assigned agent"
                  options={[{ value: '', label: 'Unassigned' }, ...agents.map((agent) => ({ value: agent.id, label: agent.name }))]}
                  onchange={assign}
                />
              </span>
            {/if}
            {#if current.handledBy === 'bot'}
              <button class="btn" onclick={takeOver}>Take over</button>
            {:else}
              {#if current.handledBy === 'waiting'}
                <button class="btn primary" onclick={takeOver}>Take over</button>
              {/if}
              <button class="btn" onclick={handBack}>Hand back to bot</button>
            {/if}
          {:else}
            <span class="hint">{agentName(current.assignedTo)}</span>
          {/if}
          {#if canDelete}
            <MoreMenu><button onclick={() => (confirmingDelete = true)}>Delete conversation</button></MoreMenu>
          {/if}
        </header>

        {#if current.handledBy === 'waiting'}
          <p class="notice warn banner">
            {#if store.hasTeam}
              The contact asked for an agent{current.assignedTo ? `, and ${agentName(current.assignedTo)} is assigned` : ''}. The bot won't answer in the meantime.
            {:else}
              The contact asked to talk to a person. The bot won't answer in the meantime.
            {/if}
          </p>
        {:else if current.handledBy === 'agent'}
          <p class="notice banner">
            {#if store.hasTeam}
              {current.assignedTo ? `${agentName(current.assignedTo)} is handling this conversation.` : 'An agent is handling this conversation.'} The bot won't answer until it's handed back.
            {:else}
              You're handling this conversation. The bot won't answer until you hand it back.
            {/if}
          </p>
        {:else if botPaused}
          <p class="notice warn banner">{store.hasTeam ? 'The owner paused the whole bot' : 'The whole bot is paused'}, so it isn't answering any conversation.</p>
        {/if}

        <div class="thread" bind:this={thread} onscroll={trackScroll} data-testid="thread">
          {#each messages as message (message.id)}
            <div class="message {message.direction}" class:human={message.author.kind === 'human'}>
              <span class="author">{authorLabel(message)}</span>
              <div class="bubble" class:failed={message.status === 'failed'}>{message.body}</div>
              <span class="time">
                {time(message.createdAt)}
                {#if message.status === 'read'}· Read{:else if message.status === 'delivered'}· Delivered{/if}
              </span>
              {#if message.error}<span class="error">{message.error}</span>{/if}
            </div>
          {:else}
            <p class="hint none">No messages yet. Simulate the first one below.</p>
          {/each}
        </div>

        <div class="composer">
          {#if store.can('conversations.create') && !canReply}
            <p class="notice">Your role can read conversations on {bot.name}, but not reply.</p>
          {:else if !canReply}
            <p class="notice">You don't have permission to reply to conversations.</p>
          {:else}
            {#if outsideWindow}
              <p class="notice danger">
                More than 24 hours have passed since the contact last wrote, so {service?.provider} will reject free-form text.
              </p>
            {/if}
            <form onsubmit={sendReply}>
              <input bind:value={() => drafts[current.id] ?? '', (value) => (drafts[current.id] = value)} placeholder={`Reply to ${current.contactName}`} aria-label="Reply" />
              <button class="btn primary" disabled={!drafts[current.id]?.trim() || sending[current.id]}>Send</button>
            </form>
            {#if current.handledBy === 'bot' && !botPaused}
              <p class="hint">Replying takes this conversation over from the bot.</p>
            {/if}
          {/if}
        </div>

        {#if !REAL_API}
          <form class="simulate" onsubmit={sendInbound}>
            <span class="tag">Demo</span>
            <input bind:value={() => inbounds[current.id] ?? '', (value) => (inbounds[current.id] = value)} placeholder="Simulate a message from the contact" aria-label="Simulate contact message" />
            <button class="btn small" disabled={!inbounds[current.id]?.trim()}>Simulate</button>
          </form>
        {/if}
      {:else}
        <div class="pick">
          <h2>Choose a conversation</h2>
          <p>You'll be able to see its history, take it over from the bot, and reply.</p>
        </div>
      {/if}
    </section>
  </div>
{/if}

{#if confirmingDelete && current}
  <Modal title="Delete conversation" onclose={() => (confirmingDelete = false)}>
    <p>You're about to delete the conversation with {current.contactName} and its entire history. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (confirmingDelete = false)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={removeConversation}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .inbox { display: grid; grid-template-columns: 330px minmax(0, 1fr); height: 100%; min-height: 0; }
  .list { background: var(--surface); border-right: 1px solid var(--line); display: flex; flex-direction: column; min-height: 0; }
  .list-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 1rem; }
  .list-head h1 { font-size: 1.05rem; }
  ul { list-style: none; margin: 0; padding: 0; overflow-y: auto; }
  li a {
    display: grid;
    gap: 0.2rem;
    padding: 0.75rem 1rem;
    color: inherit;
    text-decoration: none;
    border-top: 1px solid var(--line);
  }
  li a:hover { background: var(--bg); }
  li a.on { background: var(--selected); }
  .contact { font-weight: 550; }
  .item-head { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
  .none-yet { padding: 0.75rem 1rem; border-top: 1px solid var(--line); }
  .preview { font-size: 0.84rem; color: var(--text-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .filters { display: grid; gap: 0.5rem; padding: 0 1rem 0.75rem; }
  .tabs { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 2px; padding: 2px; border-radius: 8px; background: var(--surface-2); }
  .tabs button { padding: 0.28rem 0.1rem; border: 0; border-radius: 6px; background: none; color: var(--text-2); font: 500 0.76rem var(--body); cursor: pointer; white-space: nowrap; }
  .tabs button span { color: var(--text-3); font-weight: 400; }
  .tabs button.on { background: var(--surface); color: var(--text); box-shadow: 0 1px 2px rgb(28 24 54 / 12%); }
  .filter-row { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 0.4rem; }
  .filter-row.alone { grid-template-columns: minmax(0, 1fr); }
  .filter-row input, .filter-row :global(.combo input) { padding-block: 0.3rem; font-size: 0.82rem; }
  .assignee { font-size: 0.76rem; font-weight: 500; color: var(--text-2); }
  .assignee.unassigned { color: var(--warn-text); }
  .assign { display: block; width: 170px; }
  .chat { display: flex; flex-direction: column; min-height: 0; min-width: 0; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; padding: 0.75rem 1rem; background: var(--surface); border-bottom: 1px solid var(--line); }
  .who { flex: 1; min-width: 150px; }
  .who p { font-size: 0.82rem; color: var(--text-2); }
  .back { display: none; font-size: 1.25rem; text-decoration: none; color: var(--text); }
  .banner { border-radius: 0; }
  .thread { flex: 1; min-height: 0; overflow-y: auto; display: flex; flex-direction: column; gap: 0.75rem; padding: 1rem; }
  .message { display: grid; gap: 0.15rem; max-width: min(520px, 88%); justify-items: start; align-self: flex-start; }
  .message.out { align-self: flex-end; justify-items: end; }
  .author { font-size: 0.74rem; font-weight: 500; color: var(--text-2); }
  .message.human .author { color: var(--warn-text); }
  .bubble {
    padding: 0.5rem 0.75rem;
    border-radius: 10px;
    background: var(--surface);
    border: 1px solid var(--line);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 0.92rem;
  }
  .out .bubble { background: var(--bubble-out); border-color: transparent; }
  .human .bubble { background: var(--warn-soft); }
  .bubble.failed { background: var(--danger-soft); }
  .time { font-size: 0.72rem; color: var(--text-3); }
  .error { font-size: 0.78rem; color: var(--danger); max-width: 40ch; }
  .none { text-align: center; margin: auto; }
  .composer { padding: 0.75rem 1rem; display: grid; gap: 0.5rem; background: var(--surface); border-top: 1px solid var(--line); }
  form { display: flex; gap: 0.4rem; }
  .simulate { align-items: center; padding: 0.55rem 1rem; background: var(--surface-2); border-top: 1px dashed var(--line-strong); }
  .simulate input { padding-block: 0.3rem; font-size: 0.85rem; }
  .tag { font-size: 0.7rem; font-weight: 600; color: var(--warn-text); }
  .pick { margin: auto; padding: 2rem; text-align: center; color: var(--text-2); display: grid; gap: 0.4rem; }
  .pick h2 { color: var(--text); }

  @media (max-width: 820px) {
    .inbox { grid-template-columns: minmax(0, 1fr); }
    .chat { display: none; }
    .inbox.open .list { display: none; }
    .inbox.open .chat { display: flex; }
    .back { display: block; }
  }
</style>
