<script lang="ts">
  import RefreshCw from '@lucide/svelte/icons/refresh-cw';
  import { api } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import Combobox from '../lib/components/Combobox.svelte';
  import { SERVICES, templateAccount } from '../lib/services';
  import { store } from '../lib/store.svelte';
  import {
    fillSamples,
    TEMPLATE_LANGUAGES,
    TEMPLATE_LIMITS,
    TEMPLATE_STATUS,
    templateVariables,
    validateTemplateContent,
    validateTemplateName,
  } from '../lib/templates';
  import { TEMPLATE_CATEGORIES, type MessageTemplate, type TemplateButton, type TemplateCategory } from '../lib/types';

  let { botId }: { botId: string } = $props();

  type Draft = {
    id: string | null;
    wasApproved: boolean;
    name: string;
    language: string;
    category: TemplateCategory;
    header: string;
    body: string;
    footer: string;
    samples: Record<string, string>;
    buttons: TemplateButton[];
  };

  const blank = (): Draft => ({
    id: null,
    wasApproved: false,
    name: '',
    language: 'en_US',
    category: 'utility',
    header: '',
    body: '',
    footer: '',
    samples: {},
    buttons: [],
  });

  let draft = $state<Draft | null>(null);
  let viewing = $state<MessageTemplate | null>(null);
  let removing = $state<MessageTemplate | null>(null);

  const data = $derived(store.data);
  const bot = $derived(data.bots.find((item) => item.id === botId) ?? null);
  const service = $derived(bot ? SERVICES[bot.service] : null);
  const account = $derived(bot ? templateAccount(bot) : null);
  const templates = $derived(
    account ? data.templates.filter((item) => item.accountId === account).sort((a, b) => a.name.localeCompare(b.name)) : [],
  );
  // Los templates son de la cuenta, así que otros bots de la misma cuenta ven los mismos.
  const sharedWith = $derived(data.bots.filter((item) => item.id !== botId && templateAccount(item) === account && account));
  const canEdit = $derived(store.can('bots.edit'));

  const variables = $derived(draft ? templateVariables(draft) : []);
  const issues = $derived.by(() => {
    if (!draft) return [];
    const nameIssue = draft.id ? null : validateTemplateName(draft.name);
    return [...(nameIssue ? [nameIssue] : []), ...validateTemplateContent(draft)];
  });

  const languageLabel = (id: string) => TEMPLATE_LANGUAGES.find((item) => item.id === id)?.label ?? id;
  const capitalize = (text: string) => text[0].toUpperCase() + text.slice(1);
  const date = (value: number) =>
    new Intl.DateTimeFormat('en-US', { month: 'short', day: 'numeric', timeZone: data.organization.timeZone }).format(value);

  const edit = (template: MessageTemplate) => {
    draft = {
      id: template.id,
      wasApproved: template.status === 'approved',
      name: template.name,
      language: template.language,
      category: template.category,
      header: template.header,
      body: template.body,
      footer: template.footer,
      samples: { ...template.samples },
      buttons: template.buttons.map((button) => ({ ...button })),
    };
  };

  async function save() {
    if (!draft) return;
    const { id, name, language, category, header, body, footer, samples, buttons } = $state.snapshot(draft);
    const content = { category, header, body, footer, samples, buttons };
    const done = await store.run(async () => {
      if (id) await api.updateTemplate(id, content);
      else await api.createTemplate(botId, { ...content, name, language });
      return true;
    }, `Sent to ${service?.provider} for review.`);
    if (done) draft = null;
  }

  async function remove() {
    if (!removing) return;
    const { id } = removing;
    await store.run(() => api.deleteTemplate(id), 'Template deleted.');
    removing = null;
  }

  const sync = () => store.run(() => api.syncTemplates(botId), 'Templates are up to date.');
  const review = (id: string, approved: boolean) => store.run(() => api.demo.reviewTemplate(id, approved));
</script>

{#snippet preview(content: { header: string; body: string; footer: string; samples: Record<string, string>; buttons: TemplateButton[] })}
  <div class="phone" data-testid="template-preview">
    <div class="wa-bubble">
      {#if content.header.trim()}<strong>{fillSamples(content.header, content.samples)}</strong>{/if}
      <p class:empty-text={!content.body.trim()}>{fillSamples(content.body, content.samples) || 'Your message'}</p>
      {#if content.footer.trim()}<small>{content.footer}</small>{/if}
    </div>
    {#each content.buttons as button, index (index)}
      <div class="wa-button">{button.text || 'Button'}</div>
    {/each}
  </div>
{/snippet}

<div class="page">
  {#if !store.can('bots.view')}
    <div class="card empty">
      <h2>You don't have permission to view bots</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else if !bot || !service}
    <div class="card empty">
      <h2>We couldn't find this bot</h2>
      <a class="btn" href="#/bots">Go to bots</a>
    </div>
  {:else if !service.templates}
    <div class="card empty">
      <h2>{service.label} doesn't use templates</h2>
    </div>
  {:else}
    <div class="page-head">
      <div>
        <h1>Templates</h1>
        <p>Messages approved by {service.provider}. They're the only way to write to a contact more than 24 hours after their last message.</p>
      </div>
      {#if account}
        <div class="head-actions">
          <button class="btn" onclick={sync}><RefreshCw size={14} />Sync</button>
          {#if canEdit}<button class="btn primary" onclick={() => (draft = blank())}>Create template</button>{/if}
        </div>
      {/if}
    </div>

    {#if !account}
      <div class="card empty">
        <h2>Connect this bot first</h2>
        <p>Templates belong to a {service.templates.accountLabel}, and this bot doesn't have one yet.</p>
        {#if canEdit}<a class="btn primary" href={`#/bots/${bot.id}/settings`}>Set up the connection</a>{/if}
      </div>
    {:else}
      <p class="hint account">
        {service.templates.accountLabel} {account}{sharedWith.length > 0 ? ` · Shared with ${sharedWith.map((item) => item.name).join(', ')}` : ''}
      </p>

      {#if templates.length === 0}
        <div class="card empty">
          <h2>No templates yet</h2>
          <p>Create the first one and send it to {service.provider} for review.</p>
        </div>
      {:else}
        <div class="card table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th scope="col">Name</th>
                <th scope="col">Category</th>
                <th scope="col">Language</th>
                <th scope="col">Status</th>
                <th scope="col">Updated</th>
                <th scope="col"><span class="sr">Actions</span></th>
              </tr>
            </thead>
            <tbody>
              {#each templates as template (template.id)}
                {@const status = TEMPLATE_STATUS[template.status]}
                <tr>
                  <td>
                    <button class="name" onclick={() => (viewing = template)}>{template.name}</button>
                    {#if template.rejectedReason}<span class="reason">{template.rejectedReason}</span>{/if}
                  </td>
                  <td>{capitalize(template.category)}</td>
                  <td>{languageLabel(template.language)}</td>
                  <td><span class="badge {status.tone}"><span class="dot"></span>{status.label}</span></td>
                  <td class="muted">{date(template.updatedAt)}</td>
                  <td class="end">
                    {#if template.status === 'pending'}
                      <span class="demo-tag">Demo</span>
                      <button class="btn small" onclick={() => review(template.id, true)}>Approve</button>
                      <button class="btn small" onclick={() => review(template.id, false)}>Reject</button>
                    {/if}
                    {#if canEdit}
                      {#if template.status !== 'pending'}
                        <button class="btn small" onclick={() => edit(template)}>Edit</button>
                      {/if}
                      <button class="btn small ghost" onclick={() => (removing = template)}>Delete</button>
                    {/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    {/if}
  {/if}
</div>

{#if draft}
  <Modal wide title={draft.id ? `Edit ${draft.name}` : 'Create template'} onclose={() => (draft = null)}>
    <div class="editor">
      <div class="form">
        {#if !draft.id}
          <label class="field">
            Name
            <!-- svelte-ignore a11y_autofocus -->
            <input bind:value={draft.name} autofocus spellcheck="false" placeholder="order_ready" />
            <span class="hint">Lowercase letters, numbers, and underscores.</span>
          </label>
          <label class="field">
            Language
            <Combobox bind:value={draft.language} options={TEMPLATE_LANGUAGES.map((language) => ({ value: language.id, label: language.label }))} />
          </label>
        {/if}
        <label class="field">
          Category
          <Combobox
            bind:value={draft.category}
            disabled={draft.wasApproved}
            options={TEMPLATE_CATEGORIES.map((category) => ({ value: category, label: capitalize(category) }))}
          />
          <span class="hint">
            {draft.wasApproved ? "An approved template's category can't change." : draft.category === 'utility' ? 'About something the contact already started, like an order.' : 'Promotions and offers. It affects what Meta charges.'}
          </span>
        </label>
        <label class="field">
          <span>Header <span class="hint">(optional)</span></span>
          <input bind:value={draft.header} maxlength={TEMPLATE_LIMITS.header} />
        </label>
        <label class="field">
          Body
          <textarea bind:value={draft.body} rows="5" maxlength={TEMPLATE_LIMITS.body} placeholder="Hi &#123;&#123;1&#125;&#125;, your order is ready."></textarea>
          <span class="hint">Use {'{{1}}'}, {'{{2}}'}… for values that change. {draft.body.length}/{TEMPLATE_LIMITS.body}</span>
        </label>
        {#each variables as number (number)}
          <label class="field">
            Sample for {`{{${number}}}`}
            <input bind:value={draft.samples[number]} placeholder="Value that Meta sees when reviewing" />
          </label>
        {/each}
        <label class="field">
          <span>Footer <span class="hint">(optional)</span></span>
          <input bind:value={draft.footer} maxlength={TEMPLATE_LIMITS.footer} />
        </label>

        <div class="buttons">
          <h3>Buttons</h3>
          {#each draft.buttons as button, index (index)}
            <div class="button-row">
              <Combobox
                bind:value={button.type}
                ariaLabel={`Button ${index + 1} type`}
                options={[
                  { value: 'quick_reply', label: 'Quick reply' },
                  { value: 'url', label: 'Link' },
                ]}
              />
              <input bind:value={button.text} maxlength={TEMPLATE_LIMITS.buttonText} placeholder="Text" aria-label={`Button ${index + 1} text`} />
              <button type="button" class="btn small ghost" aria-label={`Remove button ${index + 1}`} onclick={() => draft?.buttons.splice(index, 1)}>✕</button>
              {#if button.type === 'url'}
                <input class="wide" bind:value={button.url} type="url" placeholder="https://" aria-label={`Button ${index + 1} link`} />
              {/if}
            </div>
          {/each}
          {#if draft.buttons.length < TEMPLATE_LIMITS.buttons}
            <button type="button" class="btn small" onclick={() => draft?.buttons.push({ type: 'quick_reply', text: '' })}>+ Add button</button>
          {/if}
        </div>
      </div>

      <div class="side">
        <h3>Preview</h3>
        {@render preview(draft)}
        {#if issues.length > 0}
          <ul class="issues" data-testid="template-issues">
            {#each issues as issue, index (index)}<li>{issue}</li>{/each}
          </ul>
        {/if}
        <p class="hint">{service?.provider} reviews every template. {draft.id ? 'Editing sends it back to review.' : 'It can take a while.'}</p>
      </div>
    </div>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (draft = null)}>Cancel</button>
      <button type="submit" class="btn primary" disabled={issues.length > 0} onclick={save}>Send for review</button>
    {/snippet}
  </Modal>
{/if}

{#if viewing}
  <Modal title={viewing.name} onclose={() => (viewing = null)}>
    {@render preview(viewing)}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (viewing = null)}>Close</button>
    {/snippet}
  </Modal>
{/if}

{#if removing}
  <Modal title="Delete template" onclose={() => (removing = null)}>
    <p>You're about to delete “{removing.name}” ({languageLabel(removing.language)}) for every bot on this account.</p>
    {#if removing.status === 'approved'}
      <p class="notice warn">It's approved, so {service?.provider} won't let you create a template with this name for 30 days.</p>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (removing = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .head-actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }
  .account { margin-bottom: 0.75rem; }
  table { min-width: 760px; }
  .name { padding: 0; border: 0; background: none; color: var(--accent); font: 550 0.875rem var(--body); cursor: pointer; text-align: left; overflow-wrap: anywhere; }
  .name:hover { text-decoration: underline; }
  .reason { display: block; max-width: 34ch; font-size: 0.76rem; color: var(--danger); }
  .muted { color: var(--text-2); white-space: nowrap; }
  .end { text-align: right; white-space: nowrap; }
  .demo-tag { margin-right: 0.2rem; font-size: 0.7rem; font-weight: 600; color: var(--warn-text); }
  .editor { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 1.5rem; align-items: start; }
  .form { display: grid; gap: 0.9rem; min-width: 0; }
  .side { display: grid; gap: 0.7rem; position: sticky; top: 0; }
  .buttons { display: grid; gap: 0.5rem; justify-items: start; }
  .button-row { display: grid; grid-template-columns: 120px minmax(0, 1fr) auto; gap: 0.35rem; width: 100%; align-items: center; }
  .button-row .wide { grid-column: 1 / -1; }
  .phone { display: grid; gap: 3px; padding: 0.8rem; border-radius: 10px; background: var(--surface-2); }
  .wa-bubble { display: grid; gap: 0.3rem; padding: 0.55rem 0.7rem; border-radius: 8px; background: var(--surface); font-size: 0.85rem; overflow-wrap: anywhere; }
  .wa-bubble p { white-space: pre-wrap; }
  .wa-bubble .empty-text { color: var(--text-3); }
  .wa-bubble small { color: var(--text-3); font-size: 0.74rem; }
  .wa-button { padding: 0.4rem; border-radius: 8px; background: var(--surface); color: var(--accent); font-size: 0.82rem; font-weight: 500; text-align: center; overflow-wrap: anywhere; }
  .issues { margin: 0; padding: 0.6rem 0.6rem 0.6rem 1.5rem; border-radius: 8px; background: var(--warn-soft); color: var(--warn-text); font-size: 0.8rem; }
  @media (max-width: 720px) {
    .editor { grid-template-columns: minmax(0, 1fr); }
    .side { position: static; }
  }
</style>
