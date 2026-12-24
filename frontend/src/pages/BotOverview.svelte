<script lang="ts">
  import { api } from '../lib/api';
  import { botAddress, CONNECTION_LABELS, SERVICES } from '../lib/services';
  import { store } from '../lib/store.svelte';
  import type { Message } from '../lib/types';

  let { botId }: { botId: string } = $props();

  const DAY_MS = 24 * 60 * 60 * 1000;

  const data = $derived(store.data);
  const bot = $derived(data.bots.find((item) => item.id === botId) ?? null);
  const service = $derived(bot ? SERVICES[bot.service] : null);
  const connection = $derived(bot ? CONNECTION_LABELS[bot.connection.status] : null);
  const flowName = $derived(data.flowOptions.find((flow) => flow.id === bot?.flowId)?.name ?? 'Unknown flow');
  const canSeeConversations = $derived(store.canOnBot('conversations.view', botId));

  const lastMessage = (conversationId: string): Message | undefined =>
    data.messages
      .filter((message) => message.conversationId === conversationId)
      .reduce<Message | undefined>((last, message) => (!last || message.createdAt > last.createdAt ? message : last), undefined);

  const conversations = $derived(
    data.conversations
      .filter((item) => item.botId === botId)
      .map((conversation) => ({ conversation, last: lastMessage(conversation.id) }))
      .sort((a, b) => (b.last?.createdAt ?? 0) - (a.last?.createdAt ?? 0)),
  );
  const waiting = $derived(conversations.filter(({ conversation }) => conversation.handledBy === 'waiting').length);
  const withAgent = $derived(conversations.filter(({ conversation }) => conversation.handledBy === 'agent').length);
  const messagesToday = $derived.by(() => {
    const ids = conversations.map(({ conversation }) => conversation.id);
    const since = Date.now() - DAY_MS;
    return data.messages.filter((message) => ids.includes(message.conversationId) && message.createdAt > since).length;
  });

  const time = (value: number) =>
    new Intl.DateTimeFormat('en-US', {
      month: 'short',
      day: 'numeric',
      hour: 'numeric',
      minute: '2-digit',
      timeZone: data.organization.timeZone,
    }).format(value);

  function toggle() {
    if (!bot) return;
    const { id, name } = bot;
    const next = bot.status === 'active' ? 'paused' : 'active';
    void store.run(
      () => api.setBotStatus(id, next),
      next === 'paused' ? `“${name}” paused.` : `“${name}” is answering again.`,
    );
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
        <h1>{bot.name}</h1>
        <p>{service.label}{botAddress(bot) ? ` · ${botAddress(bot)}` : ''} · Flow: {flowName}</p>
      </div>
      {#if store.isOwner}
        <button class={bot.status === 'active' ? 'btn warn' : 'btn primary'} onclick={toggle}>
          {bot.status === 'active' ? 'Pause bot' : 'Resume bot'}
        </button>
      {:else}
        <span class="hint">Only the owner can pause the bot.</span>
      {/if}
    </div>

    {#if bot.connection.status !== 'connected'}
      <p class="notice warn intro">
        This bot isn't connected to {service.provider} yet, so it can't receive messages.
        {#if store.can('bots.edit')}<a href={`#/bots/${bot.id}/settings`}>Set up the connection</a>{/if}
      </p>
    {/if}

    <div class="metrics">
      <div class="card metric">
        <span>Status</span>
        <span class="badge {bot.status === 'active' ? 'ok' : 'warn'}"><span class="dot"></span>{bot.status === 'active' ? 'Active' : 'Paused'}</span>
      </div>
      <div class="card metric">
        <span>Connection</span>
        <span class="badge {connection.tone}"><span class="dot"></span>{connection.label}</span>
      </div>
      {#if canSeeConversations}
        <div class="card metric"><span>{store.hasTeam ? 'Waiting for an agent' : 'Waiting for you'}</span><strong data-testid="waiting">{waiting}</strong></div>
        <div class="card metric"><span>{store.hasTeam ? 'With an agent' : 'With you'}</span><strong data-testid="with-agent">{withAgent}</strong></div>
        <div class="card metric"><span>Messages, last 24 hours</span><strong>{messagesToday}</strong></div>
      {/if}
    </div>

    {#if canSeeConversations}
      <section class="section">
        <div class="section-head">
          <h2>Recent conversations</h2>
          <a class="btn small" href={`#/bots/${bot.id}/conversations`}>View all</a>
        </div>
        <div class="card">
          {#each conversations.slice(0, 5) as { conversation, last } (conversation.id)}
            <a class="recent" href={`#/bots/${bot.id}/conversations/${conversation.id}`}>
              <strong>{conversation.contactName}</strong>
              <span class="preview">{last?.body.split('\n')[0] ?? 'No messages yet'}</span>
              <span class="when">{last ? time(last.createdAt) : ''}</span>
            </a>
          {:else}
            <p class="none">No conversations yet.</p>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>

<style>
  .intro { margin-bottom: 1rem; justify-content: flex-start; }
  .intro a { color: inherit; font-weight: 550; }
  .metrics { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 0.75rem; margin-bottom: 2rem; }
  .metric { display: grid; gap: 0.45rem; justify-items: start; padding: 0.85rem 1rem; }
  .metric > span:first-child { font-size: 0.8rem; color: var(--text-2); }
  .metric strong { font-size: 1.4rem; font-weight: 600; line-height: 1.2; }
  .recent {
    display: grid;
    grid-template-columns: 170px minmax(0, 1fr) auto;
    gap: 1rem;
    align-items: center;
    padding: 0.7rem 1.1rem;
    border-bottom: 1px solid var(--line);
    color: inherit;
    text-decoration: none;
  }
  .recent:last-child { border-bottom: 0; }
  .recent:hover { background: var(--bg); }
  .recent strong { font-weight: 550; }
  .preview { color: var(--text-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .when { font-size: 0.8rem; color: var(--text-3); white-space: nowrap; }
  .none { padding: 1.5rem; text-align: center; color: var(--text-2); }
  @media (max-width: 640px) {
    .recent { grid-template-columns: minmax(0, 1fr) auto; }
    .preview { grid-column: 1 / -1; grid-row: 2; }
  }
</style>
