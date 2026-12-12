<script lang="ts">
  import { REAL_API } from '../lib/config';
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import { OWNER_INFO, roleLabel } from '../lib/permissions';
  import { store } from '../lib/store.svelte';
  import { OWNER_ROLE } from '../lib/types';

  let adding = $state(false);
  let name = $state('');
  let email = $state('');
  let newRole = $state('');
  let removing = $state<string | null>(null);

  const members = $derived(store.data.members);

  function changeRole(userId: string, value: string) {
    void store.run(() => api.setMemberRole(userId, value || null), 'Role updated.');
  }

  async function add() {
    const done = await store.run(async () => {
      await api.addMember({ name, email, role: newRole || null });
      return true;
    }, 'Member added.');
    if (done) {
      adding = false;
      name = '';
      email = '';
      newRole = '';
    }
  }

  async function remove(userId: string) {
    await store.run(() => api.removeMember(userId), 'Member removed.');
    removing = null;
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Team</h1>
      <p>Each member has one role, and the role decides what they can do.</p>
    </div>
    {#if store.isOwner && !REAL_API}
      <button class="btn primary" onclick={() => (adding = true)}>Add member</button>
    {/if}
  </div>

  {#if !store.isOwner}
    <p class="notice intro">Only the owner can change the team and its roles.</p>
  {/if}

  <div class="card table-wrap">
    <table class="data-table">
      <thead>
        <tr>
          <th scope="col">Member</th>
          <th scope="col">Role</th>
          <th scope="col"><span class="sr">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each members as member (member.id)}
          {@const isOwner = member.role === OWNER_ROLE}
          <tr>
            <td>
              <span class="who">{member.name}</span>
              {#if member.id === store.data.user.id}<span class="badge">You</span>{/if}
              <span class="hint block">{member.email}</span>
            </td>
            <td class="role">
              {#if isOwner}
                {OWNER_INFO.label}
              {:else if store.isOwner}
                <select
                  value={member.role ?? ''}
                  aria-label={`Role for ${member.name}`}
                  onchange={(event) => changeRole(member.id, event.currentTarget.value)}
                >
                  <option value="">No role</option>
                  {#each store.data.roles as role (role.id)}
                    <option value={role.id}>{role.name}</option>
                  {/each}
                </select>
              {:else if member.role}
                {roleLabel(store.data.roles, member.role)}
              {:else}
                <span class="hint">No role</span>
              {/if}
            </td>
            <td class="end">
              {#if store.isOwner && !isOwner}
                {#if removing === member.id}
                  <button class="btn small danger" onclick={() => remove(member.id)}>Confirm</button>
                  <button class="btn small ghost" onclick={() => (removing = null)}>Cancel</button>
                {:else}
                  <button class="btn small ghost" onclick={() => (removing = member.id)}>Remove</button>
                {/if}
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

{#if adding}
  <Modal title="Add member" onclose={() => (adding = false)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={name} autofocus />
    </label>
    <label class="field">
      Email
      <input type="email" bind:value={email} placeholder="name@example.com" />
    </label>
    <label class="field">
      Role
      <select bind:value={newRole}>
        <option value="">No role</option>
        {#each store.data.roles as role (role.id)}
          <option value={role.id}>{role.name}</option>
        {/each}
      </select>
      <span class="hint">Without a role, they can only see the example flows.</span>
    </label>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (adding = false)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!name.trim() || !email.trim()} onclick={add}>Add</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .intro { margin-bottom: 1rem; }
  table { min-width: 520px; }
  .who { font-weight: 550; }
  .role { width: 210px; }
  .end { text-align: right; white-space: nowrap; }
  .block { display: block; }
</style>
