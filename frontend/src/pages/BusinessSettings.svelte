<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const settings = $derived(store.data.settings);
  const user = $derived(store.data.user);

  let name = $state(untrack(() => settings.name));
  let timeZone = $state(untrack(() => settings.timeZone));

  // El navegador no lista todas las zonas válidas: la guardada se agrega para que siempre se vea.
  const timeZones = [...new Set(['UTC', untrack(() => timeZone), ...Intl.supportedValuesOf('timeZone')])];

  const dirty = $derived(name !== settings.name || timeZone !== settings.timeZone);

  function save() {
    void store.run(() => api.updateSettings({ name, timeZone }), 'Settings saved.');
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Business</h1>
      <p>Your business details for this Botear installation.</p>
    </div>
  </div>

  <section class="section">
    <div class="section-head"><h2>General</h2></div>
    <div class="card">
      <label class="row">
        <span class="row-text">Business name</span>
        <span class="row-control"><input bind:value={name} /></span>
      </label>
      <label class="row">
        <span class="row-text">Time zone<span class="hint">Used to show message times.</span></span>
        <span class="row-control">
          <select bind:value={timeZone}>
            {#each timeZones as zone (zone)}
              <option value={zone}>{zone.replaceAll('_', ' ')}</option>
            {/each}
          </select>
        </span>
      </label>
      <div class="row">
        <span class="row-text">Account</span>
        <span>{user.name} <span class="hint">{user.email}</span></span>
      </div>
      <div class="row-actions">
        <button class="btn primary" disabled={!dirty || !name.trim()} onclick={save}>Save</button>
      </div>
    </div>
  </section>
</div>
