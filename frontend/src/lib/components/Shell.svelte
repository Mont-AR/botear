<script lang="ts">
  import BotIcon from '@lucide/svelte/icons/bot';
  import Cable from '@lucide/svelte/icons/cable';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import KeyRound from '@lucide/svelte/icons/key-round';
  import LayoutGrid from '@lucide/svelte/icons/layout-grid';
  import Menu from '@lucide/svelte/icons/menu';
  import Settings from '@lucide/svelte/icons/settings';
  import Sparkles from '@lucide/svelte/icons/sparkles';
  import PanelRightClose from '@lucide/svelte/icons/panel-right-close';
  import PanelRightOpen from '@lucide/svelte/icons/panel-right-open';
  import Workflow from '@lucide/svelte/icons/workflow';
  import type { Snippet } from 'svelte';
  import { edition } from '$edition';
  import { assistant } from '../assistant/session.svelte';
  import { REAL_API } from '../config';
  import { router } from '../router.svelte';
  import { SERVICES } from '../services';
  import { store } from '../store.svelte';
  import AssistantPanel from './AssistantPanel.svelte';

  let { children }: { children: Snippet } = $props();

  let menuOpen = $state(false);
  let lastBotId = $state<string | null>(null);

  const section = $derived(router.segments[0] ?? 'flows');
  const sub = $derived(router.segments[1]);
  const routeBotId = $derived(section === 'bots' ? (sub ?? null) : null);
  const botPage = $derived(router.segments[2] ?? 'overview');
  const bots = $derived(store.data.bots);
  const canViewBots = $derived(store.can('bots.view'));
  const canViewConversations = $derived(store.can('conversations.view'));
  // El bot abierto en el menú: el de la página, el último usado o el primero.
  const openBotId = $derived(
    bots.find((bot) => bot.id === routeBotId)?.id ?? bots.find((bot) => bot.id === lastBotId)?.id ?? bots[0]?.id,
  );

  $effect(() => {
    if (routeBotId) lastBotId = routeBotId;
  });

  // El asistente existe solo cuando hay una conexión de IA.
  $effect(() => {
    void store.ready;
    void store.isOwner;
    void store.data.aiConnections.map((connection) => connection.id).join();
    void store.data.aiTasks.assistant;
    assistant.sync();
  });

  const panelOpen = $derived(assistant.available && assistant.open);

  $effect(() => {
    void router.segments;
    menuOpen = false;
  });

  const hasTemplates = (botId: string) => {
    const bot = bots.find((item) => item.id === botId);
    return !!bot && !!SERVICES[bot.service].templates;
  };

  const botItems = (botId: string) => [
    ...(store.can('bots.view') ? [{ id: 'overview', label: 'Overview', href: `#/bots/${botId}` }] : []),
    ...(store.canOnBot('conversations.view', botId) ? [{ id: 'conversations', label: 'Conversations', href: `#/bots/${botId}/conversations` }] : []),
    // Solo los servicios con templates muestran esta vista.
    ...(store.can('bots.view') && hasTemplates(botId) ? [{ id: 'templates', label: 'Templates', href: `#/bots/${botId}/templates` }] : []),
    ...(store.can('bots.view') ? [{ id: 'settings', label: 'Settings', href: `#/bots/${botId}/settings` }] : []),
  ];

  const orgLinks = [
    ...edition.pages,
    { id: 'settings', label: edition.words.settings.label, icon: Settings },
    { id: 'apis', label: 'API connections', icon: Cable },
    { id: 'ai', label: 'AI connections', icon: Sparkles },
    // Los tokens son de cada persona: cualquiera los ve, sea cual sea su rol.
    { id: 'mcp', label: 'MCP access', icon: KeyRound },
  ];
  const orgPage = $derived(sub ?? orgLinks[0].id);

  const crumbs = $derived.by(() => {
    if (section === 'flows') {
      const flow = [...store.data.flows, ...store.data.examples].find((item) => item.id === sub);
      return [{ label: 'Flows', href: '#/flows' }, ...(flow ? [{ label: flow.name }] : [])];
    }
    if (section === 'bots') {
      const bot = bots.find((item) => item.id === sub);
      const page = botItems(sub ?? '').find((item) => item.id === botPage);
      return [
        { label: 'Bots', href: canViewBots ? '#/bots' : undefined },
        ...(bot ? [{ label: bot.name, href: store.can('bots.view') ? `#/bots/${bot.id}` : undefined }, { label: page?.label ?? '' }] : []),
      ];
    }
    if (section === 'organization') {
      return [{ label: edition.words.group }, { label: orgLinks.find((link) => link.id === orgPage)?.label ?? '' }];
    }
    return [];
  });
</script>

<div class="shell" class:with-assistant={panelOpen}>
  <aside>
    <div class="top">
      <a class="brand" href="#/flows">
        <span class="logo" aria-hidden="true"><i></i><i></i></span>
        <span class="names">
          <span>Botear</span>
          <small>{store.data.organization.name}</small>
        </span>
      </a>
      <button class="btn small menu" aria-expanded={menuOpen} aria-label="Menu" onclick={() => (menuOpen = !menuOpen)}><Menu size={16} /></button>
    </div>

    <div class="panel" class:open={menuOpen}>
      <nav aria-label="Main">
        <a href="#/flows" class:active={section === 'flows'} aria-current={section === 'flows' ? 'page' : undefined}>
          <Workflow size={16} />Flows
        </a>

        {#if canViewBots || (canViewConversations && bots.length > 0)}
          <div class="group">
            <h2>Bots</h2>
            {#if canViewBots}
              <a href="#/bots" class:active={section === 'bots' && !sub} aria-current={section === 'bots' && !sub ? 'page' : undefined}>
                <LayoutGrid size={16} />Overview
              </a>
            {/if}
            {#each bots as bot (bot.id)}
              {@const items = botItems(bot.id)}
              {@const open = bot.id === openBotId}
              <a class="bot-name" href={items[0]?.href} aria-expanded={open}>
                <BotIcon size={16} />
                <span class="bot-text">
                  <span>{bot.name}</span>
                  <small>{SERVICES[bot.service].shortLabel}{bot.status === 'paused' ? ' · Paused' : ''}</small>
                </span>
                {#if open}<ChevronDown size={14} />{:else}<ChevronRight size={14} />{/if}
              </a>
              {#if open}
                <div class="bot-items">
                  {#each items as item (item.id)}
                    {@const active = routeBotId === bot.id && botPage === item.id}
                    <a href={item.href} class:active aria-current={active ? 'page' : undefined}>{item.label}</a>
                  {/each}
                </div>
              {/if}
            {/each}
          </div>
        {/if}

        <div class="group">
          <h2>{edition.words.group}</h2>
          {#each orgLinks as link (link.id)}
            {@const active = section === 'organization' && orgPage === link.id}
            <a href={`#/organization/${link.id}`} class:active aria-current={active ? 'page' : undefined}>
              <link.icon size={16} />{link.label}
            </a>
          {/each}
        </div>
      </nav>

      {#if REAL_API}
        <div class="demo">
          {#if edition.Account}<edition.Account />{:else}<span class="field">Signed in as {store.data.user.name}</span>{/if}
          <div class="demo-links">
            <button class="link" onclick={() => store.signOut()}>Sign out</button>
            <a href="#/privacy">Privacy</a>
          </div>
        </div>
      {:else}
      <div class="demo">
        {#if edition.Account}<edition.Account />{:else}<span class="field">Demo: signed in as {store.data.user.name}</span>{/if}
        <div class="demo-links">
          <button class="link" onclick={() => store.resetDemo()}>Reset data</button>
          <a href="#/privacy">Privacy</a>
        </div>
      </div>
      {/if}
    </div>
  </aside>

  <div class="content">
    <nav class="crumbs" aria-label="Breadcrumb">
      {#each crumbs as crumb, index (index)}
        {#if index > 0}<ChevronRight size={14} aria-hidden="true" />{/if}
        {#if crumb.href && index < crumbs.length - 1}
          <a href={crumb.href}>{crumb.label}</a>
        {:else}
          <span class:current={index === crumbs.length - 1} aria-current={index === crumbs.length - 1 ? 'page' : undefined}>{crumb.label}</span>
        {/if}
      {/each}
      {#if assistant.available}
        <button
          class="btn small assistant-toggle"
          aria-expanded={assistant.open}
          aria-controls="assistant-panel"
          onclick={() => assistant.toggle()}
        >
          {#if assistant.open}<PanelRightClose size={15} />{:else}<PanelRightOpen size={15} />{/if}
          Assistant
          {#if !assistant.open && assistant.approval}
            <span class="badge needs">Needs you</span>
          {:else if !assistant.open && assistant.running}
            <span class="dot" aria-label="Working"></span>
          {/if}
        </button>
      {/if}
    </nav>
    <main>{@render children()}</main>
  </div>

  {#if panelOpen}
    <div class="assistant-slot" id="assistant-panel"><AssistantPanel /></div>
  {/if}
</div>

<style>
  .shell { display: grid; grid-template-columns: 256px minmax(0, 1fr); height: 100dvh; }
  .shell.with-assistant { grid-template-columns: 256px minmax(0, 1fr) clamp(320px, 28vw, 400px); }
  .assistant-slot { min-height: 0; min-width: 0; }
  .assistant-toggle { margin-left: auto; gap: 0.35rem; flex: none; }
  .assistant-toggle .dot { width: 7px; height: 7px; border-radius: 50%; background: var(--accent); animation: pulse 1.2s ease-in-out infinite; }
  .assistant-toggle .needs { background: var(--warn-soft); color: var(--warn-text); }
  @keyframes pulse { 50% { opacity: 0.35; } }
  @media (prefers-reduced-motion: reduce) { .assistant-toggle .dot { animation: none; } }
  aside {
    background: var(--sidebar);
    border-right: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    min-height: 0;
    overflow-y: auto;
  }
  .top { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 0.7rem 0.9rem; border-bottom: 1px solid var(--line); min-height: 52px; }
  .menu { display: none; }
  .brand { display: flex; align-items: center; gap: 0.6rem; color: var(--text); text-decoration: none; min-width: 0; }
  .names { display: grid; line-height: 1.2; font-weight: 600; min-width: 0; }
  .names small { font-size: 0.75rem; font-weight: 400; color: var(--text-2); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .logo {
    display: inline-flex;
    flex: none;
    gap: 2px;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    border-radius: 7px;
    background: var(--accent);
  }
  .logo i { width: 6px; height: 6px; border-radius: 50%; background: var(--cyan); }
  .logo i:last-child { background: var(--magenta); }
  .panel { display: flex; flex-direction: column; flex: 1; gap: 1rem; padding: 0.75rem 0.65rem; }
  nav a { color: var(--text); text-decoration: none; }
  .panel nav { display: grid; gap: 0.1rem; }
  .panel nav > a, .group > a {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.38rem 0.6rem;
    border-radius: 7px;
    font-size: 0.875rem;
    font-weight: 450;
  }
  .panel nav a:hover { background: var(--surface-2); }
  .panel nav a.active { background: var(--selected); color: var(--selected-text); font-weight: 550; }
  .panel nav a :global(svg) { flex: none; color: var(--text-2); }
  .panel nav a.active :global(svg) { color: var(--selected-text); }
  .group { display: grid; gap: 0.1rem; margin-top: 1rem; }
  .group h2 { padding: 0 0.6rem 0.3rem; font-size: 0.8rem; font-weight: 450; letter-spacing: 0; color: var(--text-3); }
  .bot-text { display: grid; flex: 1; min-width: 0; line-height: 1.25; }
  .bot-text small { font-size: 0.72rem; font-weight: 400; color: var(--text-2); }
  .bot-items { display: grid; gap: 0.1rem; margin: 0.1rem 0 0.25rem 1.05rem; padding-left: 0.5rem; border-left: 1px solid var(--line-control); }
  .bot-items a { padding: 0.3rem 0.6rem; border-radius: 7px; font-size: 0.85rem; font-weight: 450; }
  .demo { margin-top: auto; display: grid; gap: 0.4rem; padding-top: 0.75rem; border-top: 1px solid var(--line); font-size: 0.78rem; }
  .demo > :global(.field) { font-size: 0.75rem; font-weight: 400; color: var(--text-2); }
  .demo > :global(.field .combo input) { font-size: 0.8rem; padding-block: 0.28rem; }
  .demo-links { display: flex; justify-content: space-between; gap: 0.5rem; }
  .link { background: none; border: 0; padding: 0; font: inherit; color: var(--accent); cursor: pointer; }
  .link:hover { text-decoration: underline; }
  .content { display: grid; grid-template-rows: auto minmax(0, 1fr); min-width: 0; min-height: 0; }
  .crumbs {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-height: 52px;
    padding: 0.5rem clamp(1rem, 3vw, 1.5rem);
    font-size: 0.875rem;
    color: var(--text-2);
    background: var(--surface);
    border-bottom: 1px solid var(--line);
    overflow-x: auto;
    white-space: nowrap;
  }
  .crumbs a { color: var(--text-2); }
  .crumbs a:hover { color: var(--text); text-decoration: underline; }
  .crumbs .current { color: var(--text); font-weight: 550; }
  main { overflow-y: auto; min-width: 0; min-height: 0; display: flex; flex-direction: column; }

  @media (max-width: 820px) {
    .shell { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
    aside { border-right: 0; border-bottom: 1px solid var(--line); max-height: 85dvh; }
    .menu { display: inline-flex; }
    .panel { display: none; }
    .panel.open { display: flex; }
    .demo { margin-top: 0; }
    .crumbs { min-height: 42px; }
    .shell.with-assistant { grid-template-columns: minmax(0, 1fr); }
    .assistant-slot { position: fixed; inset: 0 0 0 auto; width: min(100vw, 420px); z-index: 50; box-shadow: var(--shadow); }
  }
</style>
