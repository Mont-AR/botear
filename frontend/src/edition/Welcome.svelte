<script lang="ts">
  import { auth, ApiError } from '../lib/api';
  import { store } from '../lib/store.svelte';

  let { mode }: { mode: 'setup' | 'login' | 'offline' } = $props();

  let name = $state('');
  let organization = $state('');
  let email = $state('');
  let password = $state('');
  let busy = $state(false);
  let error = $state('');

  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      if (mode === 'setup') {
        await auth.setup({ name, organization, email, password, timeZone });
      } else {
        await auth.login(email, password);
      }
    } catch (failure) {
      error = failure instanceof ApiError ? failure.message : 'Something went wrong. Please try again.';
      busy = false;
      return;
    }
    password = '';
    try {
      await store.enter();
    } catch {
      // La cuenta ya está: lo que falló es cargar los datos. Se arranca de nuevo, sin repetir el formulario.
      await store.init();
    } finally {
      busy = false;
    }
  }
</script>

<main class="wrap">
  <div class="card box">
    <h1>Botear</h1>
    {#if mode === 'offline'}
      <p>Botear isn't responding. Check that it's running and try again.</p>
      <button class="btn primary" onclick={() => store.init()}>Try again</button>
    {:else}
      {#if mode === 'setup'}
        <p>Create your account for this installation. It stays on this computer.</p>
      {:else}
        <p>Sign in to continue.</p>
      {/if}
      <form onsubmit={submit}>
        {#if mode === 'setup'}
          <label class="field">
            <span>Your name</span>
            <input bind:value={name} autocomplete="name" required />
          </label>
          <label class="field">
            <span>Business name</span>
            <input bind:value={organization} autocomplete="organization" required />
          </label>
        {/if}
        <label class="field">
          <span>Email</span>
          <input type="email" bind:value={email} autocomplete="email" required />
        </label>
        <label class="field">
          <span>Password</span>
          <input
            type="password"
            bind:value={password}
            autocomplete={mode === 'setup' ? 'new-password' : 'current-password'}
            minlength={mode === 'setup' ? 8 : undefined}
            required
          />
          {#if mode === 'setup'}<span class="hint">At least 8 characters.</span>{/if}
        </label>
        {#if error}<p class="notice warn" role="alert">{error}</p>{/if}
        <button class="btn primary" type="submit" disabled={busy}>
          {mode === 'setup' ? 'Create account' : 'Sign in'}
        </button>
      </form>
    {/if}
  </div>
</main>

<style>
  .wrap { min-height: 100vh; display: grid; place-items: center; padding: 1.5rem; }
  .box { width: min(400px, 100%); padding: 1.75rem; display: grid; gap: 0.9rem; }
  h1 { margin: 0; font-size: 1.4rem; }
  p { margin: 0; color: var(--text-2); }
  form { display: grid; gap: 0.85rem; }
  .field { display: grid; gap: 0.3rem; font-weight: 500; font-size: 0.9rem; }
  .btn { justify-self: start; }
</style>
