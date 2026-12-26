<script lang="ts">
  import { REAL_API } from '../lib/config';
  import { api, ApiError } from '../lib/api';
  import Modal from '../lib/components/Modal.svelte';
  import Combobox from '../lib/components/Combobox.svelte';
  import { store } from '../lib/store.svelte';
  import { checkOptions, effortOptions, fitOptions, MAX_CONNECTION_TOKENS, MIN_CONNECTION_TOKENS, noOptionsHint, reasons, thinkingOptions } from '../lib/aiOptions';
  import { AI_TASKS, connectionFor } from '../lib/aiTasks';
  import { AI_PROVIDERS, type AiConnection, type AiEffort, type AiModel, type AiProviderId, type AiTask, type AiThinking } from '../lib/types';

  type Draft = {
    id: string | null;
    name: string;
    provider: AiProviderId;
    model: string;
    baseUrl: string;
    secret: string;
    secretSet: boolean;
    /** Vacío (null): Botear elige. Un campo numérico da un número, o null si se borra. */
    maxTokens: number | null;
    thinking: AiThinking;
    effort: AiEffort;
  };

  const MANUAL = '__manual';

  let draft = $state<Draft | null>(null);
  let removing = $state<AiConnection | null>(null);
  let testing = $state<string | null>(null);
  let replies = $state<Record<string, string>>({});

  // Modelos que ofrece el proveedor con la URL y la clave del formulario.
  let models = $state<AiModel[] | null>(null);
  let modelsError = $state('');
  let loadingModels = $state(false);
  /** Escribir el modelo a mano, cuando el proveedor no los lista o el que se busca no está. */
  let manual = $state(false);
  let loadedFor = '';
  let previousProvider: AiProviderId | null = null;
  /** Las opciones avanzadas se ven abiertas si la conexión ya usa alguna. */
  let advancedOpen = $state(false);
  let requestId = 0;
  let checking = $state(false);
  /** Por qué no pasó la prueba, y con qué datos: si cambian, ya no vale. `canSave`: falló el proveedor, no el formulario. */
  let failure = $state<{ message: string; tested: string; canSave: boolean } | null>(null);

  const connections = $derived(store.data.aiConnections);
  const canSee = $derived(store.can('flows.view'));
  const provider = (id: AiProviderId) => AI_PROVIDERS.find((item) => item.id === id) ?? AI_PROVIDERS[0];
  const current = $derived(draft ? provider(draft.provider) : null);
  const selectedModel = $derived(draft && models ? (models.find((item) => item.id === draft!.model) ?? null) : null);
  const modelOptions = $derived.by(() => {
    if (!draft || !models) return [];
    const options = models.map((item) => ({ value: item.id, label: item.name && item.name !== item.id ? `${item.name} (${item.id})` : item.id }));
    if (draft.model && !models.some((item) => item.id === draft!.model)) options.unshift({ value: draft.model, label: `${draft.model} (not in the list)` });
    return options;
  });
  /** Lo que cambia el resultado de la prueba. */
  const tested = $derived(
    draft ? JSON.stringify([draft.provider, draft.model, draft.baseUrl, draft.secret, draft.maxTokens, draft.thinking, draft.effort]) : '',
  );
  const failed = $derived(failure?.tested === tested ? failure : null);
  const thinkingChoices = $derived(draft ? thinkingOptions(selectedModel, draft.thinking) : []);
  const effortChoices = $derived(draft ? effortOptions(selectedModel, draft.thinking, draft.effort) : []);

  const effortLabel: Record<string, string> = { low: 'low', medium: 'medium', high: 'high', xhigh: 'extra high', max: 'max' };
  /** Resumen de las opciones avanzadas para la tarjeta de la conexión. */
  function summary(connection: AiConnection): string {
    const parts: string[] = [];
    if (connection.maxTokens) parts.push(`up to ${connection.maxTokens.toLocaleString('en-US')} tokens`);
    if (connection.thinking === 'off') parts.push("doesn't think");
    else if (connection.thinking) parts.push('thinks');
    const effort = connection.provider === 'openai' && !reasons(connection.model) ? '' : connection.effort;
    if (effort) parts.push(`${effortLabel[effort]} effort`);
    return parts.join(' · ');
  }

  const open = (item?: AiConnection) => {
    draft = {
      id: item?.id ?? null,
      name: item?.name ?? '',
      provider: item?.provider ?? 'anthropic',
      model: item?.model ?? '',
      baseUrl: item && item.baseUrl !== provider(item.provider).defaultUrl ? item.baseUrl : '',
      secret: '',
      secretSet: !!item?.secretSet,
      maxTokens: item?.maxTokens || null,
      thinking: item?.thinking ?? '',
      // Una conexión guardada antes de la regla puede tener esfuerzo en un modelo que no razona.
      effort: item && item.provider === 'openai' && !reasons(item.model) ? '' : (item?.effort ?? ''),
    };
    failure = null;
    checking = false;
    advancedOpen = !!(draft.maxTokens || draft.thinking || draft.effort);
    previousProvider = draft.provider;
    resetModels();
    loadModels();
  };

  /** Olvida la lista y descarta la que esté en camino, que es de otro formulario o proveedor. */
  function resetModels() {
    requestId++;
    loadingModels = false;
    models = null;
    modelsError = '';
    manual = false;
    loadedFor = '';
  }

  /** Con lo cargado alcanza para pedir los modelos: la clave (nueva o guardada) y la URL. */
  function canLoad(d: Draft): boolean {
    const p = provider(d.provider);
    if (!d.baseUrl.trim() && !p.defaultUrl) return false;
    return !p.keyRequired || !!d.secret.trim() || d.secretSet;
  }

  async function loadModels(force = false) {
    if (!draft || !canLoad(draft)) return;
    const { id, provider: providerId, baseUrl, secret } = draft;
    const key = `${providerId}|${baseUrl.trim()}|${secret.trim()}`;
    if (!force && key === loadedFor) return;
    loadedFor = key;
    const mine = ++requestId;
    loadingModels = true;
    modelsError = '';
    try {
      const result = await api.listAiModels({ id, provider: providerId, baseUrl, secret });
      if (mine !== requestId || !draft) return;
      models = result.models;
      modelsError = result.models.length === 0 ? "The provider didn't list any models. Write the model name." : '';
      manual = result.models.length === 0;
    } catch (error) {
      if (mine !== requestId) return;
      models = null;
      modelsError = error instanceof ApiError ? error.message : 'The models could not be loaded.';
      manual = true;
    } finally {
      if (mine === requestId) loadingModels = false;
    }
  }

  function changeProvider() {
    if (!draft || draft.provider === previousProvider) return;
    previousProvider = draft.provider;
    draft.model = '';
    draft.thinking = '';
    draft.effort = '';
    resetModels();
    loadModels();
  }

  function changeModel(value: string) {
    if (!draft) return;
    if (value === MANUAL) {
      manual = true;
      return;
    }
    const fitted = fitOptions(selectedModel, draft.thinking, draft.effort);
    draft.thinking = fitted.thinking;
    draft.effort = fitted.effort;
  }

  function changeThinking() {
    if (!draft) return;
    if (draft.thinking === 'off' && (draft.effort === 'xhigh' || draft.effort === 'max')) draft.effort = '';
  }

  /** Lo que se manda al servicio. Tira el mismo error que daría él, antes de mandar un número con decimales. */
  function inputOf({ name, provider: providerId, model, baseUrl, secret, thinking, effort, ...rest }: Draft) {
    const maxTokens = rest.maxTokens ?? 0;
    // Sin modelo, solo se revisa el número: el servicio da el mensaje que corresponde ("Enter the model name").
    const named = !!model.trim();
    const problem = checkOptions(providerId, model.trim(), maxTokens, named ? thinking : '', named ? effort : '');
    if (problem) throw new ApiError('invalid', problem);
    return { name, provider: providerId, model, baseUrl, secret, maxTokens, thinking, effort };
  }

  async function testAndSave() {
    if (!draft || checking) return;
    const mine = draft;
    const sent = tested;
    checking = true;
    failure = null;
    let reply: string;
    try {
      ({ reply } = await api.testAiDraft(mine.id, inputOf(mine)));
    } catch (error) {
      if (draft !== mine) return;
      checking = false;
      if (error instanceof ApiError && error.code === 'unauthorized') return store.fail(error);
      failure = {
        message: error instanceof ApiError ? error.message : 'The connection could not be tested.',
        tested: sent,
        canSave: !(error instanceof ApiError) || error.code === 'upstream' || error.code === 'unavailable',
      };
      return;
    }
    if (draft !== mine) return;
    checking = false;
    // Si se cambió algo mientras se probaba, lo que hay en el formulario no está probado.
    if (tested === sent) await save(reply);
  }

  async function save(reply = '') {
    if (!draft) return;
    const mine = draft;
    const saved = await store.run(() => api.saveAiConnection(mine.id, inputOf(mine)), 'Connection saved.');
    if (!saved) return;
    replies = { ...replies, [saved.id]: reply };
    if (draft === mine) draft = null;
  }

  async function remove() {
    if (!removing) return;
    const { id } = removing;
    await store.run(() => api.deleteAiConnection(id), 'Connection deleted.');
    removing = null;
  }

  const chooseTask = (task: AiTask, connectionId: string) =>
    store.run(() => api.saveAiTasks({ ...store.data.aiTasks, [task]: connectionId }), 'Saved.');

  /** Sin elegir: el asistente usa la primera conexión y las demás tareas, la del asistente. */
  const taskOptions = (task: AiTask) => {
    const options = connections.map((item) => ({ value: item.id, label: `${item.name} · ${item.model}` }));
    return task === 'assistant' ? options : [{ value: '', label: 'Same as the assistant' }, ...options];
  };
  const taskValue = (task: AiTask) => (task === 'assistant' ? (connectionFor(store.data, task)?.id ?? '') : store.data.aiTasks[task]);

  async function test(connection: AiConnection) {
    testing = connection.id;
    const result = await store.run(() => api.testAiConnection(connection.id));
    testing = null;
    if (result) replies = { ...replies, [connection.id]: result.reply };
  }
</script>

<div class="page">
  <div class="page-head">
    <div>
      <h1>AI connections</h1>
      <p>The AI that answers in AI steps of your flows and helps you build flows by chat. Keys stay here and never appear in a flow.</p>
    </div>
    {#if store.isOwner}
      <button class="btn primary" onclick={() => open()}>Add connection</button>
    {/if}
  </div>

  {#if !canSee}
    <div class="card empty">
      <h2>You don't have permission to view AI connections</h2>
      <p>Ask the organization owner for access.</p>
    </div>
  {:else}
    {#if !store.isOwner}
      <p class="notice intro">Only the owner can change AI connections.</p>
    {/if}

    {#if connections.length === 0}
      <div class="card empty">
        <h2>No AI connections yet</h2>
        <p>Connect Claude, ChatGPT, DeepSeek, Gemini, Groq, OpenRouter, OpenCode or a model running in LM Studio.</p>
      </div>
    {:else}
      <div class="connections">
        {#each connections as connection (connection.id)}
          <section class="card connection" aria-label={connection.name}>
            <header>
              <div class="title">
                <h2>{connection.name}</h2>
                <p class="meta">{provider(connection.provider).name} · <code>{connection.model}</code></p>
                {#if summary(connection)}
                  <p class="meta">{summary(connection)}</p>
                {/if}
                {#if connection.baseUrl !== provider(connection.provider).defaultUrl}
                  <p class="meta">{connection.baseUrl}</p>
                {/if}
              </div>
              {#if connection.secretSet}
                <span class="badge ok"><span class="dot"></span>Key saved</span>
              {:else if provider(connection.provider).keyRequired}
                <span class="badge">No key</span>
              {/if}
              {#if store.isOwner}
                <span class="buttons">
                  <button class="btn small" aria-label={`Test ${connection.name}`} disabled={testing === connection.id} onclick={() => test(connection)}>
                    {testing === connection.id ? 'Testing…' : 'Test'}
                  </button>
                  <button class="btn small" aria-label={`Edit ${connection.name}`} onclick={() => open(connection)}>Edit</button>
                  <button class="btn small ghost" aria-label={`Delete ${connection.name}`} onclick={() => (removing = connection)}>Delete</button>
                </span>
              {/if}
            </header>
            {#if replies[connection.id]}
              <p class="reply"><span class="hint">The model answered:</span> {replies[connection.id]}</p>
            {/if}
          </section>
        {/each}
      </div>
      {#if store.isOwner && connections.length > 1}
        <section class="card tasks" aria-label="What each AI does">
          <h2>What each AI does</h2>
          <p class="meta">Use one AI for everything, or choose another for some tasks. The assistant hands them the work.</p>
          <div class="task-list">
            {#each AI_TASKS as task (task.id)}
              <div class="task">
                <div>
                  <strong>{task.name}</strong>
                  <p class="meta">{task.hint}</p>
                </div>
                <Combobox value={taskValue(task.id)} options={taskOptions(task.id)} ariaLabel={task.name} onchange={(connectionId) => chooseTask(task.id, connectionId)} />
              </div>
            {/each}
          </div>
        </section>
      {/if}
    {/if}
  {/if}
</div>

{#if draft && current}
  <Modal title={draft.id ? 'Edit connection' : 'Add connection'} onclose={() => (draft = null)}>
    <label class="field">
      Name
      <!-- svelte-ignore a11y_autofocus -->
      <input bind:value={draft.name} autofocus placeholder="Sales assistant" />
    </label>
    <label class="field">
      Provider
      <Combobox bind:value={draft.provider} options={AI_PROVIDERS.map((item) => ({ value: item.id, label: item.name }))} onchange={changeProvider} />
    </label>
    <label class="field">
      {#if current.defaultUrl}
        <span>URL <span class="hint">(optional)</span></span>
      {:else}
        URL
      {/if}
      <input bind:value={draft.baseUrl} onblur={() => loadModels()} type="url" spellcheck="false" placeholder={current.defaultUrl || 'http://host.docker.internal:1234/v1'} />
      <span class="hint">
        {#if current.defaultUrl}
          Leave it empty to use {current.defaultUrl}.
        {:else}
          The address of LM Studio's local server, ending in /v1.{#if REAL_API}
            For LM Studio on this computer, use host.docker.internal instead of localhost.{/if}
        {/if}
      </span>
    </label>
    <label class="field">
      {#if current.keyRequired}
        API key
      {:else}
        <span>API key <span class="hint">(optional)</span></span>
      {/if}
      <input
        bind:value={draft.secret}
        onblur={() => loadModels()}
        type="password"
        autocomplete="off"
        placeholder={draft.secretSet ? 'Saved. Leave empty to keep it.' : ''}
      />
      <span class="hint">It can be replaced but never shown again.</span>
    </label>
    <div class="field model">
      <span class="label-row">
        {#if models && models.length > 0 && !manual}<span>Model</span>{:else}<label for="ai-model">Model</label>{/if}
        <button type="button" class="link" disabled={loadingModels || !canLoad(draft)} onclick={() => loadModels(true)}>
          {loadingModels ? 'Loading models…' : models ? 'Reload models' : 'Load models'}
        </button>
      </span>
      {#if models && models.length > 0 && !manual}
        <Combobox
          bind:value={draft.model}
          options={modelOptions}
          actions={[{ value: MANUAL, label: 'Write another model…' }]}
          placeholder="Choose a model…"
          ariaLabel="Model"
          onchange={changeModel}
        />
        <span class="hint">The models this URL and key can use.</span>
      {:else}
        <input id="ai-model" bind:value={draft.model} spellcheck="false" placeholder={current.modelPlaceholder} />
        <span class="hint">
          {#if modelsError}
            {modelsError}
          {:else if models && manual}
            Exactly as your provider shows it. <button type="button" class="link" onclick={() => (manual = false)}>Choose from the list</button>
          {:else}
            Exactly as your provider shows it, or load the models once the {current.keyRequired ? 'key' : 'URL'} is in.
          {/if}
        </span>
      {/if}
    </div>
    <details class="advanced" bind:open={advancedOpen}>
      <summary>Advanced options</summary>
      <div class="advanced-body">
      <label class="field">
        <span>Max tokens per answer <span class="hint">(optional)</span></span>
        <input bind:value={draft.maxTokens} type="number" inputmode="numeric" min={MIN_CONNECTION_TOKENS} max={MAX_CONNECTION_TOKENS} step="1" placeholder="Automatic" />
        <span class="hint">
          The most the model can use for each answer, thinking included, up to {MAX_CONNECTION_TOKENS.toLocaleString('en-US')}{#if selectedModel?.maxTokens}
            (this model allows {selectedModel.maxTokens.toLocaleString('en-US')}){/if}. Empty: Botear chooses for each use.
        </span>
      </label>
      {#if thinkingChoices.length > 1}
        <label class="field">
          Thinking
          <Combobox bind:value={draft.thinking} options={thinkingChoices} ariaLabel="Thinking" onchange={changeThinking} />
          <span class="hint">Thinking gives better answers to hard questions, but takes longer and uses more tokens.</span>
        </label>
      {/if}
      {#if effortChoices.length > 1}
        <label class="field">
          Effort
          <Combobox bind:value={draft.effort} options={effortChoices} ariaLabel="Effort" />
          <span class="hint">Lower effort answers faster and costs less. Higher effort is for harder tasks.</span>
        </label>
      {/if}
      {#if thinkingChoices.length <= 1 && effortChoices.length <= 1}
        <p class="hint">{noOptionsHint(draft.provider, draft.model, !!models, !!selectedModel, !models && !!modelsError)}</p>
      {/if}
      </div>
    </details>
    {#if failed}
      <p class="notice danger" role="alert">{failed.message}</p>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (draft = null)}>Cancel</button>
      {#if failed?.canSave}
        <button type="submit" class="btn primary" onclick={() => save()}>Save anyway</button>
      {:else}
        <button type="submit" class="btn primary" disabled={checking} onclick={testAndSave}>{checking ? 'Testing…' : 'Test & save'}</button>
      {/if}
    {/snippet}
  </Modal>
{/if}
{#if removing}
  <Modal title="Delete connection" onclose={() => (removing = null)}>
    <p>You're about to delete “{removing.name}” and its key. This can't be undone.</p>
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (removing = null)}>Cancel</button>
      <button type="submit" class="btn danger" onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .intro { margin-bottom: 1rem; }
  .connections { display: grid; gap: 1rem; }
  .connection { overflow: hidden; }
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; padding: 0.9rem 1rem; }
  .title { flex: 1 1 14rem; min-width: 0; }
  h2 { font-size: 0.95rem; }
  .meta { margin: 0.1rem 0 0; color: var(--text-2); font-size: 0.82rem; overflow-wrap: anywhere; }
  .buttons { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 0.8rem; }
  .label-row { display: flex; justify-content: space-between; align-items: baseline; gap: 0.5rem; }
  .model { display: grid; gap: 0.3rem; font-size: 0.85rem; font-weight: 500; }
  .link { border: 0; background: none; padding: 0; color: var(--accent, inherit); font: inherit; font-weight: 400; cursor: pointer; text-decoration: underline; }
  .link:disabled { opacity: 0.6; cursor: default; text-decoration: none; }
  .advanced { border: 1px solid var(--line); border-radius: 8px; padding: 0.6rem 0.8rem; }
  .advanced-body { display: grid; gap: 0.8rem; margin-top: 0.8rem; }
  .advanced summary { cursor: pointer; font-size: 0.85rem; font-weight: 500; }
  .advanced .hint { margin: 0; }
  .tasks { margin-top: 1rem; padding: 0.9rem 1rem; }
  .task-list { display: grid; gap: 0.8rem; margin-top: 0.8rem; }
  .task { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 18rem); gap: 0.4rem 1rem; align-items: center; font-size: 0.88rem; }
  @media (max-width: 640px) { .task { grid-template-columns: minmax(0, 1fr); } }
  .reply { margin: 0; padding: 0.75rem 1rem; border-top: 1px solid var(--line); font-size: 0.88rem; white-space: pre-wrap; }
</style>
