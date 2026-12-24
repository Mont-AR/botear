<script lang="ts">
  import { untrack } from 'svelte';
  import { edition } from '$edition';
  import { api } from '../lib/api';
  import Combobox from '../lib/components/Combobox.svelte';
  import { store } from '../lib/store.svelte';
  import { OWNER_ROLE } from '../lib/types';

  const words = edition.words.settings;
  const organization = $derived(store.data.organization);
  const owner = $derived(store.data.members.find((user) => user.role === OWNER_ROLE));

  let name = $state(untrack(() => organization.name));
  let timeZone = $state(untrack(() => organization.timeZone));

  // El navegador no lista todas las zonas válidas: la guardada se agrega para que siempre se vea.
  const timeZones = [...new Set(['UTC', untrack(() => timeZone), ...Intl.supportedValuesOf('timeZone')])];

  const dirty = $derived(name !== organization.name || timeZone !== organization.timeZone);

  function save() {
    void store.run(() => api.updateOrganization({ name, timeZone }), 'Settings saved.');
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>{words.title}</h1>
      <p>{words.description}</p>
    </div>
  </div>

  {#if !store.isOwner}
    <p class="notice intro">Only the owner can change these settings.</p>
  {/if}

  <section class="section">
    <div class="section-head"><h2>General</h2></div>
    <div class="card">
      <label class="row">
        <span class="row-text">{words.name}</span>
        <span class="row-control"><input bind:value={name} disabled={!store.isOwner} /></span>
      </label>
      <label class="row">
        <span class="row-text">Time zone<span class="hint">Used to show message times.</span></span>
        <span class="row-control">
          <Combobox bind:value={timeZone} disabled={!store.isOwner} options={timeZones.map((zone) => ({ value: zone, label: zone.replaceAll('_', ' ') }))} />
        </span>
      </label>
      <div class="row">
        <span class="row-text">{words.owner}</span>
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
