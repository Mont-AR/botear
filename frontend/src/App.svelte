<script lang="ts">
  import { onMount } from 'svelte';
  import { edition } from '$edition';
  import Shell from './lib/components/Shell.svelte';
  import { REAL_API } from './lib/config';
  import { isAuthorizeRoute } from './lib/oauth';
  import { router } from './lib/router.svelte';
  import { store } from './lib/store.svelte';
  import AiConnections from './pages/AiConnections.svelte';
  import ApiConnections from './pages/ApiConnections.svelte';
  import Authorize from './pages/Authorize.svelte';
  import BotOverview from './pages/BotOverview.svelte';
  import BotSettings from './pages/BotSettings.svelte';
  import BotTemplates from './pages/BotTemplates.svelte';
  import Bots from './pages/Bots.svelte';
  import Conversations from './pages/Conversations.svelte';
  import FlowEditor from './pages/FlowEditor.svelte';
  import Flows from './pages/Flows.svelte';
  import McpAccess from './pages/McpAccess.svelte';
  import OrgSettings from './pages/OrgSettings.svelte';
  import Privacy from './pages/Privacy.svelte';

  onMount(() => {
    void store.init();
  });

  const section = $derived(router.segments[0] ?? 'flows');
  const param = $derived(router.segments[1]);
  const botPage = $derived(router.segments[2]);
  const user = $derived(store.ready ? store.data.user.id : '');
  // Los parámetros de una pantalla pueden venir en el mismo segmento: `#/authorize?client_id=…`.
  const screen = $derived(edition.screens.find((item) => item.route === section.split('?')[0]));
  const page = $derived(section === 'organization' ? edition.pages.find((item, index) => (param ? item.id === param : index === 0)) : undefined);
  const decode = (value: string) => {
    try {
      return decodeURIComponent(value);
    } catch {
      return value;
    }
  };
</script>

{#if section === 'privacy'}
  <Privacy />
{:else if screen && !screen.needsSession && param}
  {#key param}
    <screen.component token={decode(param)} />
  {/key}
{:else if store.screen === 'setup' || store.screen === 'login' || store.screen === 'offline'}
  <edition.Welcome mode={store.screen} />
{:else if screen?.needsSession && store.ready}
  {#key user}
    <screen.component />
  {/key}
{:else if REAL_API && isAuthorizeRoute(section) && store.ready}
  {#key user}
    <Authorize />
  {/key}
{:else if store.ready}
  <Shell>
    {#if section === 'flows' && param}
      {#key `${param}:${user}`}
        <FlowEditor flowId={param} />
      {/key}
    {:else if section === 'flows'}
      <Flows />
    {:else if section === 'bots' && !param}
      <Bots />
    {:else if section === 'bots' && !botPage}
      <BotOverview botId={param} />
    {:else if section === 'bots' && botPage === 'conversations'}
      <Conversations botId={param} conversationId={router.segments[3]} />
    {:else if section === 'bots' && botPage === 'templates'}
      <BotTemplates botId={param} />
    {:else if section === 'bots' && botPage === 'settings'}
      {#key `${param}:${user}`}
        <BotSettings botId={param} />
      {/key}
    {:else if page}
      {#key user}
        <page.component />
      {/key}
    {:else if section === 'organization' && (!param || param === 'settings')}
      {#key user}
        <OrgSettings />
      {/key}
    {:else if section === 'organization' && param === 'apis'}
      <ApiConnections />
    {:else if section === 'organization' && param === 'ai'}
      <AiConnections />
    {:else if section === 'organization' && param === 'mcp'}
      {#key user}
        <McpAccess />
      {/key}
    {:else}
      <div class="page empty">
        <h2>We couldn't find this page</h2>
        <a class="btn" href="#/flows">Go to flows</a>
      </div>
    {/if}
  </Shell>
{/if}

<div class="toasts" role="status">
  {#each store.toasts as toast (toast.id)}
    <div class="toast" class:error={toast.kind === 'error'}>{toast.text}</div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    top: 0.75rem;
    left: 50%;
    transform: translateX(-50%);
    width: max-content;
    display: grid;
    gap: 0.5rem;
    z-index: 50;
    max-width: min(380px, calc(100vw - 2rem));
  }
  .toast {
    padding: 0.65rem 0.9rem;
    border-radius: 8px;
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--line-control);
    font-size: 0.85rem;
    box-shadow: var(--shadow);
  }
  .toast.error { background: var(--danger); border-color: var(--danger); color: var(--on-accent); }
</style>
