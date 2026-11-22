<script lang="ts">
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { store } from '../lib/store.svelte';

  const organization = $derived(store.data.organization);
  const owner = $derived(store.data.members.find((user) => user.role === 'owner'));

  let name = $state(untrack(() => organization.name));
  let timeZone = $state(untrack(() => organization.timeZone));

  // El navegador no lista todas las zonas válidas: la guardada se agrega para que siempre se vea.
  const timeZones = [...new Set(['UTC', untrack(() => timeZone), ...Intl.supportedValuesOf('timeZone')])];

  const dirty = $derived(name !== organization.name || timeZone !== organization.timeZone);

  function save() {
    void store.run(() => api.updateOrganization({ name, timeZone }), 'Organization settings saved.');
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Organization settings</h1>
      <p>These settings apply to this whole Botear installation.</p>
    </div>
  </div>

  {#if !store.isOwner}
    <p class="notice intro">Only the owner can change these settings.</p>
  {/if}

  <section class="section">
    <div class="section-head"><h2>General</h2></div>
    <div class="card">
      <label class="row">
        <span class="row-text">Name</span>
        <span class="row-control"><input bind:value={name} disabled={!store.isOwner} /></span>
      </label>
      <label class="row">
        <span class="row-text">Time zone<span class="hint">Used to show message times.</span></span>
        <span class="row-control">
          <select bind:value={timeZone} disabled={!store.isOwner}>
            {#each timeZones as zone (zone)}
              <option value={zone}>{zone.replaceAll('_', ' ')}</option>
            {/each}
          </select>
        </span>
      </label>
      <div class="row">
        <span class="row-text">Owner</span>
        <span>{owner?.name} <span class="hint">{owner?.email}</span></span>
      </div>
      {#if store.isOwner}
        <div class="row-actions">
          <button class="btn primary" disabled={!dirty || !name.trim()} onclick={save}>Save</button>
        </div>
      {/if}
    </div>
  </section>
</div>

<style>
  .intro { margin-bottom: 1.25rem; }
</style>
