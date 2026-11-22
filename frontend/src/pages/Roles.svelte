<script lang="ts">
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import { conversationPermissions, isConversationPermission, MAX_ROLE_NAME, OWNER_INFO, PERMISSION_GROUPS, sameAccess, toggleAccess } from '../lib/permissions';
  import { store } from '../lib/store.svelte';
  import { OWNER_ROLE, type Permission, type Role, type RoleAccess } from '../lib/types';

  // Solo lo que cambió. Los cambios se mandan juntos con "Save changes", y crear
  // o renombrar un rol no los pisa porque se guardan aparte de los datos.
  let edits = $state.raw<Record<string, RoleAccess>>({});
  let saving = $state(false);
  let details = $state<{ id: string | null; name: string; description: string; confirmingDelete: boolean } | null>(null);
  // El bot cuyas conversaciones se ven en la matriz. Vacío es lo que vale para los bots sin permisos propios.
  let selectedBot = $state('');

  const roles = $derived(store.data.roles);
  const bots = $derived(store.data.bots);
  const userId = $derived(store.data.user.id);
  const accessOf = (role: Role): RoleAccess => edits[role.id] ?? role;
  const changed = $derived(
    roles.filter((role) => {
      const edit = edits[role.id];
      return edit && !sameAccess(edit, role);
    }),
  );
  const memberCount = (id: string) => store.data.members.filter((item) => item.role === id).length;
  const usersLabel = (id: string) => `${memberCount(id)} ${memberCount(id) === 1 ? 'user' : 'users'}`;
  const editing = $derived(details?.id ? (roles.find((role) => role.id === details?.id) ?? null) : null);
  const botId = $derived(bots.some((bot) => bot.id === selectedBot) ? selectedBot : null);
  const botName = $derived(bots.find((bot) => bot.id === botId)?.name ?? 'All bots');
  const granted = (role: Role, permission: Permission) => {
    const access = accessOf(role);
    return isConversationPermission(permission) ? conversationPermissions(access, botId).includes(permission) : access.permissions.includes(permission);
  };
  const hasOwn = (role: Role) => !!botId && Object.hasOwn(accessOf(role).conversationOverrides, botId);
  const ownCount = (role: Role) => Object.keys(accessOf(role).conversationOverrides).length;

  // Otra persona navegando no hereda lo que quedó sin guardar.
  $effect(() => {
    void userId;
    edits = {};
  });

  function toggle(role: Role, permission: Permission, enabled: boolean) {
    edits = { ...edits, [role.id]: toggleAccess(accessOf(role), botId, permission, enabled) };
  }

  async function save() {
    saving = true;
    const changes = Object.fromEntries(changed.map((role) => [role.id, accessOf(role)]));
    const saved = await store.run(async () => {
      await api.saveRoleAccess(changes);
      return true;
    }, 'Changes saved.');
    if (saved) edits = {};
    saving = false;
  }

  async function saveDetails() {
    if (!details) return;
    const { id, name, description } = details;
    const done = await store.run(async () => {
      if (id) await api.updateRole(id, { name, description });
      else await api.createRole({ name, description });
      return true;
    }, id ? 'Role updated.' : 'Role created. Choose its permissions in its column.');
    if (done) details = null;
  }

  async function removeRole() {
    if (!details?.id) return;
    const { id } = details;
    const done = await store.run(async () => {
      await api.deleteRole(id);
      return true;
    }, 'Role deleted.');
    if (done) details = null;
  }

  function useDefault(role: Role) {
    if (!botId) return;
    const access = accessOf(role);
    const { [botId]: _removed, ...conversationOverrides } = access.conversationOverrides;
    edits = { ...edits, [role.id]: { ...access, conversationOverrides } };
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>Roles and permissions</h1>
      <p>Create the roles your team needs and choose what each one can do. Changes apply to everyone with that role. Any action includes viewing, and only the owner can manage the team or pause a whole bot.</p>
    </div>
    {#if store.isOwner}
      <div class="actions">
        {#if changed.length > 0}
          <button class="btn ghost" disabled={saving} onclick={() => (edits = {})}>Discard</button>
        {/if}
        <button class="btn" onclick={() => (details = { id: null, name: '', description: '', confirmingDelete: false })}>Create role</button>
        <button class="btn primary" disabled={saving || changed.length === 0} onclick={save}>
          {saving ? 'Saving…' : 'Save changes'}
        </button>
      </div>
    {/if}
  </div>

  {#if !store.isOwner}
    <p class="notice intro">Only the owner can change roles and permissions.</p>
  {/if}

  <ul class="legend">
    <li><input type="checkbox" checked disabled tabindex="-1" aria-hidden="true" /> Allowed</li>
    <li>{@render lock()} Can't be removed</li>
  </ul>

  <div class="card table-wrap">
    <table style={`min-width: ${260 + (roles.length + 1) * 130}px`}>
      <thead>
        <tr>
          <th scope="col" class="sticky name">Permission</th>
          <th scope="col" class="center" title={OWNER_INFO.description}>
            <span class="role">{OWNER_INFO.label}</span>
            <span class="count">{usersLabel(OWNER_ROLE)}</span>
          </th>
          {#each roles as role (role.id)}
            <th scope="col" class="center" title={role.description}>
              {#if store.isOwner}
                <button
                  class="role-link"
                  aria-label={`Edit role ${role.name}`}
                  onclick={() => (details = { id: role.id, name: role.name, description: role.description, confirmingDelete: false })}
                >{role.name}</button>
              {:else}
                <span class="role">{role.name}</span>
              {/if}
              <span class="count">{usersLabel(role.id)}</span>
            </th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each PERMISSION_GROUPS as group (group.label)}
          <tr class="group">
            <th scope="colgroup" colspan={roles.length + 2}><span class="sticky-label">{group.label}</span>
              {#if group.label === 'Conversations'}
                <div class="bot-picker">
                  <label>
                    <span class="sr">Conversation permissions for</span>
                    <select bind:value={selectedBot}>
                      <option value="">All bots</option>
                      {#each bots as bot (bot.id)}
                        <option value={bot.id}>{bot.name}</option>
                      {/each}
                    </select>
                  </label>
                  <span class="hint">
                    {#if botId}
                      A role without its own settings on {botName} uses its “All bots” permissions.
                    {:else}
                      Applies to any bot without its own settings, including new ones. Choose a bot to set different permissions there.
                    {/if}
                  </span>
                </div>
              {/if}
            </th>
          </tr>
          {#if group.label === 'Conversations'}
            <tr class="scope-row">
              <td class="sticky"><span class="hint">Settings for {botName}</span></td>
              <td class="center"><span class="hint">All bots</span></td>
              {#each roles as role (role.id)}
                <td class="center">
                  {#if botId}
                    {#if hasOwn(role)}
                      <span class="own">Own settings</span>
                      <button class="link" disabled={saving || !store.isOwner} aria-label={`Use All bots permissions for ${role.name}`} onclick={() => useDefault(role)}>Use “All bots”</button>
                    {:else}
                      <span class="hint">Uses “All bots”</span>
                    {/if}
                  {:else if ownCount(role) > 0}
                    <span class="own">Own settings on {ownCount(role)} {ownCount(role) === 1 ? 'bot' : 'bots'}</span>
                  {:else}
                    <span class="hint">—</span>
                  {/if}
                </td>
              {/each}
            </tr>
          {/if}
          {#each group.permissions as permission (permission.id)}
            <tr>
              <td class="sticky">
                <span class="perm">{permission.label}</span>
                <span class="hint block">{permission.description}</span>
              </td>
              <td class="center">
                <span class="check">
                  <input type="checkbox" checked disabled aria-label={`${permission.label} for ${OWNER_INFO.label}`} />
                  {@render lock()}
                </span>
              </td>
              {#each roles as role (role.id)}
                <td class="center">
                  <span class="check">
                    <input
                      type="checkbox"
                      checked={granted(role, permission.id)}
                      disabled={!store.isOwner || saving}
                      aria-label={`${permission.label} for ${role.name}`}
                      onchange={(event) => toggle(role, permission.id, event.currentTarget.checked)}
                    />
                  </span>
                </td>
              {/each}
            </tr>
          {/each}
        {/each}
      </tbody>
    </table>
  </div>
</div>

{#if details}
  <Modal title={details.id ? 'Edit role' : 'Create role'} onclose={() => (details = null)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={details.name} maxlength={MAX_ROLE_NAME} autofocus placeholder="Sales agent" />
    </label>
    <label class="field">
      <span>Description <span class="hint">(optional)</span></span>
      <input bind:value={details.description} placeholder="Answers contacts on the sales line." />
    </label>
    {#if !details.id}
      <p class="hint">A new role starts with no permissions. You choose them in its column.</p>
    {:else if editing}
      <div class="danger-zone">
        {#if memberCount(editing.id) > 0}
          <p class="hint">To delete this role, first change the role of its {usersLabel(editing.id)} in Team.</p>
        {:else if details.confirmingDelete}
          <button type="button" class="btn small danger" onclick={removeRole}>Confirm: delete role</button>
        {:else}
          <button type="button" class="btn small ghost" onclick={() => { if (details) details.confirmingDelete = true; }}>Delete role</button>
        {/if}
      </div>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (details = null)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={!details?.name.trim()} onclick={saveDetails}>{details?.id ? 'Save' : 'Create'}</button>
    {/snippet}
  </Modal>
{/if}

{#snippet lock()}
  <svg class="lock" viewBox="0 0 24 24" role="img" aria-label="Can't be removed">
    <rect x="4" y="11" width="16" height="10" rx="2" />
    <path d="M8 11V7a4 4 0 0 1 8 0v4" />
  </svg>
{/snippet}

<style>
  .actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }
  .intro { margin-bottom: 0.9rem; }
  .legend { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 0.3rem 1rem; list-style: none; margin: 0 0 0.6rem; padding: 0; font-size: 0.8rem; color: var(--text-2); }
  .legend li { display: inline-flex; align-items: center; gap: 0.35rem; }
  .table-wrap { overflow-x: auto; position: relative; }
  table { border-collapse: separate; border-spacing: 0; width: 100%; }
  th, td { padding: 0.65rem 0.75rem; text-align: left; border-bottom: 1px solid var(--line); }
  thead th { background: var(--surface-2); font-weight: 500; }
  tbody tr:last-child td { border-bottom: 0; }
  tbody tr:not(.group):hover td { background: var(--bg); }
  .sticky { position: sticky; left: 0; z-index: 1; background: var(--surface); min-width: 250px; padding-left: 1rem; }
  thead .sticky { background: var(--surface-2); }
  .name, .role, .group th { font-size: 0.78rem; }
  .name { color: var(--text-2); font-weight: 500; }
  .role { display: block; color: var(--text); white-space: nowrap; }
  .count { display: block; font-size: 0.72rem; font-weight: 400; color: var(--text-2); }
  .group th { background: var(--bg); color: var(--text-2); font-weight: 550; padding-top: 0.9rem; padding-bottom: 0.45rem; }
  .sticky-label { position: sticky; left: 1rem; }
  .group th:first-child { padding-left: 1rem; }
  .perm { font-weight: 500; }
  .center { text-align: center; }
  .check { display: inline-flex; align-items: center; gap: 0.25rem; }
  .block { display: block; }
  input[type='checkbox'] { width: 18px; height: 18px; flex: none; accent-color: var(--accent); }
  .role-link { background: none; border: 0; padding: 0; font: inherit; font-weight: 500; font-size: 0.78rem; color: var(--text); cursor: pointer; white-space: nowrap; text-decoration: underline dotted var(--text-2); text-underline-offset: 3px; }
  .role-link:hover { text-decoration-style: solid; }
  .bot-picker { position: sticky; left: 1rem; display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem 0.75rem; margin-top: 0.5rem; max-width: min(100%, calc(100vw - 6rem)); width: fit-content; }
  .bot-picker select { width: 13rem; font-size: 0.85rem; font-weight: 400; }
  .bot-picker .hint { flex: 1 1 16rem; font-weight: 400; }
  .link { display: block; margin: 0.1rem auto 0; background: none; border: 0; padding: 0; font: inherit; font-size: 0.72rem; color: var(--accent); cursor: pointer; text-decoration: underline; white-space: nowrap; }
  .own { display: block; font-size: 0.72rem; color: var(--text); }
  .scope-row .hint { font-size: 0.72rem; }
  .danger-zone { padding-top: 0.75rem; border-top: 1px solid var(--line); }
  .lock { width: 13px; height: 13px; fill: none; stroke: var(--text-2); stroke-width: 2.2; stroke-linecap: round; stroke-linejoin: round; flex: none; }

  @media (max-width: 820px) {
    .sticky { min-width: 150px; width: 150px; max-width: 150px; padding-left: 0.75rem; }
    th, td { padding-inline: 0.5rem; }
    .sticky-label { left: 0.75rem; }
    .group th:first-child { padding-left: 0.75rem; }
  }
</style>
