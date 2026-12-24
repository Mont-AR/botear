<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { api, ApiError, validateFlow } from '../api';
  import { chosenFor, connectionFor } from '../aiTasks';
  import { REAL_API } from '../config';
  import { normalizeDefinition, previewSteps } from '../flow';
  import { router } from '../router.svelte';
  import { store } from '../store.svelte';
  import type { FlowAssistantMessage, FlowDefinition, FlowIssue } from '../types';
  import Modal from './Modal.svelte';
  import Combobox from './Combobox.svelte';

  // Sin `editing` crea un flujo nuevo. Con `editing` cambia el flujo abierto en el editor: los
  // cambios vuelven con `onapply` y se guardan con el resto, desde el editor.
  let {
    onclose,
    editing = null,
    onapply,
  }: {
    onclose: () => void;
    editing?: { definition: FlowDefinition } | null;
    onapply?: (definition: FlowDefinition) => void;
  } = $props();
  // El punto de partida es el flujo como estaba al abrir la charla.
  const original = untrack(() => (editing ? structuredClone($state.snapshot(editing.definition)) : null));

  // El servicio acepta hasta 20 mensajes: 10 pedidos y sus respuestas.
  const MAX_MESSAGES = 19;

  const connections = $derived(store.data.aiConnections);
  let connectionId = $state(connectionFor(store.data, 'flows')?.id ?? '');
  let messages = $state<FlowAssistantMessage[]>([]);
  let draft = $state<FlowDefinition | null>(original);
  let issues = $state<FlowIssue[]>(original ? validateFlow(original) : []);
  let name = $state('');
  let nameEdited = $state(false);
  let input = $state('');
  let waiting = $state(false);
  let failure = $state('');
  let saving = $state(false);
  let thread = $state<HTMLDivElement>();

  const steps = $derived(draft ? previewSteps(draft) : []);
  const full = $derived(messages.length >= MAX_MESSAGES);
  const canCreate = $derived(!!draft && issues.length === 0 && !!name.trim() && !waiting && !saving);
  const canApply = $derived(!!draft && messages.length > 1 && !waiting);

  async function scroll() {
    await tick();
    thread?.scrollTo({ top: thread.scrollHeight });
  }

  async function send() {
    const text = input.trim();
    if (!text || waiting || full || !connectionId) return;
    failure = '';
    messages.push({ role: 'user', content: text });
    input = '';
    waiting = true;
    void scroll();
    try {
      const result = await api.flowAssistant(connectionId, $state.snapshot(messages), $state.snapshot(draft), chosenFor(store.data, 'replies')?.id);
      messages.push({ role: 'assistant', content: result.reply });
      draft = result.definition && normalizeDefinition(result.definition);
      issues = result.issues;
      if (!nameEdited && result.name) name = result.name;
    } catch (error) {
      // El pedido no llegó a la charla: vuelve al cuadro para reintentarlo.
      messages.pop();
      input = text;
      failure = error instanceof ApiError ? error.message : 'Something went wrong. Please try again.';
    } finally {
      waiting = false;
      void scroll();
    }
  }

  function onkeydown(event: KeyboardEvent) {
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      void send();
    }
  }

  async function create() {
    if (!draft || !canCreate) return;
    const definition = $state.snapshot(draft);
    const flowName = name.trim();
    saving = true;
    let flow;
    try {
      const created = await api.createFlow(flowName);
      try {
        flow = await api.saveFlow(created.id, { name: flowName, definition, version: created.updatedAt });
      } catch (error) {
        await api.deleteFlow(created.id).catch(() => undefined);
        throw error;
      }
    } catch (error) {
      saving = false;
      store.fail(error);
      return;
    }
    // Ya está creado: entra a los datos ya, así se abre aunque el refresco falle.
    store.putFlow(flow, true);
    const refreshed = await store.refreshQuietly();
    saving = false;
    // Si la sesión venció, ya está en el inicio de sesión: que sepa que el flujo quedó creado.
    if (!refreshed && !store.ready) {
      store.notify(`The flow “${flow.name}” was created. Sign in again to open it.`);
      return;
    }
    store.notify('Flow created.');
    onclose();
    router.go(`/flows/${flow.id}`);
  }

  function apply() {
    if (!draft || !canApply) return;
    onapply?.($state.snapshot(draft));
    onclose();
  }

  function restart() {
    messages = [];
    draft = original;
    issues = original ? validateFlow(original) : [];
    failure = '';
    if (!nameEdited) name = '';
  }
</script>

<Modal title={editing ? 'Edit the flow with AI' : 'Create a flow with AI'} {onclose} wide>
  {#if connections.length === 0}
    <p class="notice">
      Connect an AI first: Claude, ChatGPT, DeepSeek, Gemini, Groq, OpenRouter, OpenCode, or a model in LM Studio.
      <a href="#/organization/ai" onclick={onclose}>Go to AI connections</a>
    </p>
  {:else}
    <div class="layout">
      <div class="chat">
        <div class="top">
          {#if connections.length > 1}
            <label class="field inline">
              AI
              <Combobox
                bind:value={connectionId}
                disabled={waiting}
                options={connections.map((connection) => ({ value: connection.id, label: connection.name }))}
              />
            </label>
          {:else}
            <span class="hint">With {connections[0].name}</span>
          {/if}
          {#if messages.length > 0}
            <button type="button" class="btn small" onclick={restart} disabled={waiting}>Start over</button>
          {/if}
        </div>
        <div class="thread" bind:this={thread}>
          {#if messages.length === 0}
            <p class="hint intro">
              {#if editing}
                Tell the AI what to change in this flow. For example: "Add an option to ask for the opening hours" or
                "Make the greeting friendlier."
              {:else}
                Tell the AI about your business and what the bot should do. For example: "A pizza place. Show the menu,
                answer questions about hours and delivery, and pass orders to a person."
              {/if}
            </p>
          {/if}
          {#each messages as message, index (index)}
            <div class="bubble {message.role}">{message.content}</div>
          {/each}
          {#if waiting}<div class="bubble assistant typing" aria-label="The AI is writing">The AI is building the flow…</div>{/if}
        </div>
        {#if failure}<p class="notice danger">{failure}</p>{/if}
        {#if full}
          <p class="hint">
            {editing
              ? 'This conversation is full. Apply the changes, or start over.'
              : 'This conversation is full. Create the flow and keep editing it, or start over.'}
          </p>
        {:else}
          <textarea
            rows="3"
            bind:value={input}
            {onkeydown}
            disabled={waiting}
            placeholder={draft ? 'Ask for a change' : 'Describe the flow you want'}
            aria-label="Message for the AI"
          ></textarea>
          <div class="send">
            <span class="hint">
              {#if REAL_API}Each answer is billed by your AI provider.{:else}The demo doesn't call any AI.{/if}
            </span>
            <button type="button" class="btn" onclick={send} disabled={!input.trim() || waiting}>Send</button>
          </div>
        {/if}
      </div>

      <div class="preview">
        <h3>Preview</h3>
        {#if !draft}
          <p class="hint">The flow appears here. Nothing is saved until you create it.</p>
        {:else}
          {#if editing}
            <p class="hint">
              {messages.length > 1 ? 'With the changes.' : 'The flow as it is now.'} Applying puts the changes in the editor;
              nothing is saved until you click Save.
            </p>
          {/if}
          {#if issues.length > 0}
            <div class="notice warn">
              <p>The flow has {issues.length} {issues.length === 1 ? 'issue' : 'issues'}. Ask the AI to fix it:</p>
              <ul>
                {#each issues as issue, index (index)}
                  <li>{issue.nodeId ? `${issue.nodeId}: ` : ''}{issue.message}</li>
                {/each}
              </ul>
            </div>
          {/if}
          <ol class="steps">
            {#each steps as step (step.id)}
              <li>
                <div class="step-head">
                  <strong>{step.id}</strong>
                  {#if step.kind === 'ai'}<span class="badge">AI step</span>{/if}
                  {#if step.kind === 'api'}<span class="badge">API call</span>{/if}
                  {#if step.kind === 'goto'}<span class="badge">Go back</span>{/if}
                  {#if step.id === draft.start}<span class="badge ok">Start</span>{/if}
                  {#if step.handoff}<span class="badge">Hands off to a person</span>{/if}
                </div>
                <p>{step.text}</p>
                {#if step.exits.length > 0}
                  <ul class="exits">
                    {#each step.exits as exit, index (index)}<li>{exit}</li>{/each}
                  </ul>
                {/if}
              </li>
            {/each}
          </ol>
          {#if !editing}
            <label class="field">
              Name
              <input bind:value={name} oninput={() => (nameEdited = true)} maxlength="100" />
            </label>
          {/if}
        {/if}
      </div>
    </div>
  {/if}
  {#snippet actions()}
    <button type="button" class="btn" onclick={onclose}>Cancel</button>
    {#if connections.length > 0 && editing}
      <button type="button" class="btn primary" disabled={!canApply} onclick={apply}>Apply changes</button>
    {:else if connections.length > 0}
      <button type="button" class="btn primary" disabled={!canCreate} onclick={create}>Create flow</button>
    {/if}
  {/snippet}
</Modal>

<style>
  .layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 1rem; }
  @media (max-width: 720px) { .layout { grid-template-columns: 1fr; } }
  .chat, .preview { display: flex; flex-direction: column; gap: 0.5rem; min-width: 0; }
  .top { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; min-height: 2rem; }
  .field.inline { display: flex; align-items: center; gap: 0.4rem; }
  .thread {
    height: 320px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.75rem;
    border-radius: var(--radius);
    background: var(--surface-2);
  }
  .intro { margin: auto 0; }
  .bubble {
    max-width: 90%;
    padding: 0.5rem 0.7rem;
    border-radius: 10px;
    font-size: 0.88rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--surface);
    align-self: flex-start;
  }
  .bubble.user { align-self: flex-end; background: var(--bubble-out); }
  .bubble.typing { color: var(--text-2); }
  textarea { width: 100%; resize: vertical; }
  .send { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
  .preview h3 { margin: 0; }
  .steps { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.5rem; max-height: 330px; overflow-y: auto; }
  .steps > li { border: 1px solid var(--line); border-radius: var(--radius); padding: 0.55rem 0.7rem; }
  .step-head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.35rem; font-size: 0.85rem; }
  .steps p { margin: 0.3rem 0 0; font-size: 0.86rem; white-space: pre-wrap; overflow-wrap: anywhere; }
  .exits { margin: 0.3rem 0 0; padding-left: 1rem; font-size: 0.8rem; color: var(--text-2); }
  .notice ul { margin: 0.3rem 0 0; padding-left: 1.1rem; }
  .notice p { margin: 0; }
</style>
