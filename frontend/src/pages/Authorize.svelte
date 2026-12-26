<script lang="ts">
  import { onMount } from 'svelte';
  import { edition } from '$edition';
  import { auth, ApiError } from '../lib/api';
  import Combobox from '../lib/components/Combobox.svelte';
  import { parseAuthorizeHash, type AuthorizeInfo } from '../lib/oauth';
  import { store } from '../lib/store.svelte';

  // Una app (OpenCode, Claude Code, ChatGPT u otra) pide usar Botear con el MCP. Llega acá desde
  // /oauth/authorize; la persona ya entró. El servidor valida el pedido y arma la vuelta: esta
  // pantalla nunca manda a una dirección que no haya aprobado el servidor.
  const request = parseAuthorizeHash(location.hash);

  let info = $state<AuthorizeInfo | null>(null);
  let problem = $state(request ? '' : "This link isn't a complete connection request. Start the connection again from the app.");
  let busy = $state(false);
  let leaving = $state(false);
  let error = $state('');
  // Solo las ediciones con varias organizaciones dejan elegir. Sin elegir, es la de la sesión.
  let organizations = $state<{ id: string; name: string; current: boolean }[]>([]);
  let orgId = $state('');

  const orgOptions = $derived(organizations.map((org) => ({ value: org.id, label: org.name })));

  /** Si la sesión venció, pide entrar otra vez; al volver, el pedido sigue en la dirección. */
  function message(failure: unknown): string {
    if (failure instanceof ApiError && failure.code === 'unauthorized') store.leave();
    return failure instanceof ApiError ? failure.message : 'Something went wrong. Please try again.';
  }

  onMount(async () => {
    if (!request) return;
    try {
      const [checked, mine] = await Promise.all([auth.checkAuthorization(request), edition.organizations?.() ?? []]);
      organizations = mine;
      orgId = mine.find((org) => org.current)?.id ?? '';
      info = checked;
    } catch (failure) {
      problem = message(failure);
    }
  });

  async function decide(approve: boolean) {
    if (!request || busy) return;
    busy = true;
    error = '';
    try {
      const out = approve ? await auth.approveAuthorization({ ...request, orgId }) : await auth.denyAuthorization(request);
      leaving = true;
      location.assign(out.redirectTo);
    } catch (failure) {
      error = message(failure);
      busy = false;
    }
  }
</script>

<main class="wrap">
  <div class="card box">
    <h1>Botear</h1>
    {#if problem}
      <p class="notice warn" role="alert">{problem}</p>
      <a class="btn" href="#/flows">Go to Botear</a>
    {:else if !info}
      <p>Checking the connection request…</p>
    {:else if leaving}
      <p>Going back to <strong>{info.redirectHost}</strong>…</p>
    {:else}
      <h2><strong>{info.clientName}</strong> wants to use Botear as you</h2>
      <p>
        It will act with your permissions: it can create, edit, test, import and export flows and manage bots, like you can.
      </p>
      {#if orgOptions.length > 1}
        <label class="field">
          <span>Organization</span>
          <Combobox value={orgId} options={orgOptions} disabled={busy} onchange={(value) => (orgId = value)} />
        </label>
      {:else if edition.organizations}
        <p>Organization: <strong>{organizations[0]?.name ?? store.data.organization.name}</strong></p>
      {/if}
      <div class="notice"><p>
        After you decide, you go back to <strong>{info.redirectHost}</strong>. Approve only if you started this connection. You
        can disconnect it any time in MCP access{edition.organizations ? ' of that organization' : ''}.
      </p></div>
      <p class="hint">Signed in as {store.data.user.email}.</p>
      {#if error}<p class="notice warn" role="alert">{error}</p>{/if}
      <div class="choices">
        <button class="btn primary" disabled={busy} onclick={() => decide(true)}>Approve</button>
        <button class="btn" disabled={busy} onclick={() => decide(false)}>Deny</button>
      </div>
    {/if}
  </div>
</main>

<style>
  .wrap { min-height: 100vh; display: grid; place-items: center; padding: 1.5rem; }
  .box { width: min(440px, 100%); padding: 1.75rem; display: grid; gap: 0.9rem; }
  h1 { margin: 0; font-size: 1.4rem; }
  h2 { margin: 0; font-size: 1.05rem; font-weight: 500; }
  p { margin: 0; color: var(--text-2); }
  .field { display: grid; gap: 0.3rem; font-weight: 500; font-size: 0.9rem; }
  .btn { justify-self: start; }
  .choices { display: flex; gap: 0.5rem; }
</style>
