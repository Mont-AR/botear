<script lang="ts">
  import { edition } from '$edition';
  import { SvelteFlowProvider } from '@xyflow/svelte';
  import { api, ApiError, MAX_INSTRUCTIONS_LENGTH, MAX_KNOWLEDGE_LENGTH, MAX_MESSAGE_LENGTH, validateFlow } from '../lib/api';
  import ChatTester from '../lib/components/ChatTester.svelte';
  import Combobox from '../lib/components/Combobox.svelte';
  import FlowAssistant from '../lib/components/FlowAssistant.svelte';
  import FlowCanvas from '../lib/components/FlowCanvas.svelte';
  import Modal from '../lib/components/Modal.svelte';
  import MoreMenu from '../lib/components/MoreMenu.svelte';
  import { connectionFor } from '../lib/aiTasks';
  import { connectPort, flowPorts, gotoLabel, newAiNode, newApiNode, newGotoNode, normalizeDefinition } from '../lib/flow';
  import { downloadText, exportFlow, flowFileName } from '../lib/flowFile';
  import { router } from '../lib/router.svelte';
  import { store } from '../lib/store.svelte';
  import type { AiNode, ApiNode, Flow, FlowDefinition, FlowNode, GotoNode, MessageNode } from '../lib/types';

  let { flowId }: { flowId: string } = $props();

  // El editor trabaja sobre una copia, que recién se guarda con "Guardar".
  const source = [...store.data.flows, ...store.data.examples].find((flow) => flow.id === flowId) ?? null;

  let flow = $state.raw<Flow | null>(source);
  const opened = source ? normalizeDefinition(source.definition) : { start: '', nodes: {} };
  let definition = $state.raw<FlowDefinition>(opened);
  let name = $state(source?.name ?? '');
  let savedSnapshot = $state(JSON.stringify([source?.name, opened]));

  let selectedId = $state<string | null>(null);
  let activeId = $state<string | null>(null);
  let tab = $state<'node' | 'chat'>('chat');
  let confirmingDelete = $state(false);
  let editingWithAi = $state(false);
  let saving = $state(false);

  const isExample = $derived(!!flow?.isExample);
  const readonly = $derived(isExample || !store.can('flows.edit'));
  const addConnections = $derived(`${store.isOwner ? 'Add' : 'The owner adds'} connections in ${edition.words.group}`);
  const canDuplicate = $derived(store.can('flows.create'));
  const canDelete = $derived(!isExample && store.can('flows.delete'));
  const issues = $derived(validateFlow(definition));
  const cantSave = $derived(issues.length > 0 || !name.trim() || saving);
  const dirty = $derived(JSON.stringify([name, definition]) !== savedSnapshot);

  // Salir con cambios sin guardar pide confirmación: al cerrar la pantalla se pierden.
  const unsaved = $derived(dirty && !readonly);
  const leave = () => !unsaved || confirm('This flow has unsaved changes. Leave and lose them?');
  $effect(() => {
    router.guard = leave;
    return () => {
      if (router.guard === leave) router.guard = null;
    };
  });
  // La versión guardada en Botear, que puede cambiar fuera del editor (el asistente, otra pestaña).
  const stored = $derived(store.data.flows.find((item) => item.id === flowId) ?? null);
  const changedOutside = $derived(!!flow && !!stored && stored.updatedAt > flow.updatedAt);

  /** Trae la versión guardada y descarta lo que no se guardó. */
  function loadStored() {
    if (!stored) return;
    const next = normalizeDefinition(stored.definition);
    flow = stored;
    definition = next;
    name = stored.name;
    savedSnapshot = JSON.stringify([stored.name, next]);
    if (selectedId && !next.nodes[selectedId]) selectedId = null;
  }

  // Sin cambios propios, el editor toma solo la versión nueva.
  $effect(() => {
    if (changedOutside && !dirty) loadStored();
  });
  const selected = $derived(selectedId ? (definition.nodes[selectedId] ?? null) : null);
  const botUsing = $derived(store.data.bots.find((bot) => bot.flowId === flowId));
  const nodeIds = $derived(Object.keys(definition.nodes));

  const connections = $derived(store.data.apiConnections);
  const aiConnections = $derived(store.data.aiConnections);

  const summary = (id: string) => {
    const node = definition.nodes[id];
    if (node?.kind === 'api') return `API call: ${node.method} ${node.path}`;
    if (node?.kind === 'ai') {
      const text = node.message.trim() || 'No message';
      return `AI: ${text.length > 42 ? `${text.slice(0, 42)}…` : text}`;
    }
    if (node?.kind === 'goto') {
      const text = node.message.trim();
      return text ? `${gotoLabel(node.mode)}: ${text.length > 30 ? `${text.slice(0, 30)}…` : text}` : gotoLabel(node.mode);
    }
    const text = node?.message.trim() || 'No message';
    const label = text.length > 42 ? `${text.slice(0, 42)}…` : text;
    return id === definition.start ? `Start: ${label}` : label;
  };

  type AfterMessage = 'options' | 'text' | 'handoff' | 'end';
  const AFTER_OPTIONS: { value: AfterMessage; label: string }[] = [
    { value: 'options', label: 'The contact picks an option' },
    { value: 'text', label: 'The contact writes an answer' },
    { value: 'handoff', label: 'Hand off to an agent' },
    { value: 'end', label: 'End the conversation' },
  ];
  const afterOf = (node: MessageNode): AfterMessage =>
    node.handoff ? 'handoff' : node.freeText ? 'text' : node.options.length > 0 ? 'options' : 'end';

  function setNode(id: string, node: FlowNode) {
    definition = { ...definition, nodes: { ...definition.nodes, [id]: node } };
  }

  function updateMessage(id: string, changes: Partial<MessageNode>) {
    setNode(id, { ...(definition.nodes[id] as MessageNode), ...changes });
  }

  function updateApi(id: string, changes: Partial<ApiNode>) {
    setNode(id, { ...(definition.nodes[id] as ApiNode), ...changes });
  }

  function updateAi(id: string, changes: Partial<AiNode>) {
    setNode(id, { ...(definition.nodes[id] as AiNode), ...changes });
  }

  function updateGoto(id: string, changes: Partial<GotoNode>) {
    setNode(id, { ...(definition.nodes[id] as GotoNode), ...changes });
  }

  const GOTO_MODES: { value: GotoNode['mode']; label: string }[] = [
    { value: 'start', label: 'Back to start, keeping the saved answers' },
    { value: 'restart', label: 'Start over, clearing the saved answers' },
  ];

  function updateAiOption(id: string, index: number, label: string) {
    const node = definition.nodes[id] as AiNode;
    updateAi(id, { options: node.options.map((option, i) => (i === index ? { ...option, label } : option)) });
  }

  function updateOption(id: string, index: number, changes: { label?: string; value?: string }) {
    const node = definition.nodes[id] as MessageNode;
    updateMessage(id, { options: node.options.map((option, i) => (i === index ? { ...option, ...changes } : option)) });
  }

  function setAfter(id: string, after: AfterMessage) {
    const node = definition.nodes[id] as MessageNode;
    updateMessage(id, {
      options: after === 'options' ? (node.options.length > 0 ? node.options : [{ label: '', next: null }]) : [],
      freeText: after === 'text' ? { next: node.freeText?.next ?? null } : undefined,
      handoff: after === 'handoff' ? true : undefined,
      saveAs: after === 'handoff' || after === 'end' ? undefined : node.saveAs,
    });
  }

  function connect(id: string, portId: string, target: string | null) {
    setNode(id, connectPort(definition.nodes[id], portId, target));
  }

  function addNode(kind: 'message' | 'api' | 'ai' | 'goto', from?: { nodeId: string; portId: string }): string {
    const id = `n-${crypto.randomUUID().slice(0, 8)}`;
    const origin = from ? definition.nodes[from.nodeId] : null;
    const portIndex = origin ? flowPorts(origin).findIndex((port) => port.id === from!.portId) : 0;
    const positions = Object.values(definition.nodes).map((node) => node.position);
    const position = origin
      ? { x: origin.position.x + 340, y: origin.position.y + portIndex * 150 }
      : { x: Math.max(0, ...positions.map((p) => p.x)) + 80, y: Math.max(0, ...positions.map((p) => p.y)) + 170 };
    const node: FlowNode =
      kind === 'api'
        ? newApiNode(position)
        : kind === 'ai'
          ? newAiNode(position, connectionFor(store.data, 'replies')?.id)
          : kind === 'goto'
            ? newGotoNode(position)
            : { message: '', options: [], position };
    definition = { ...definition, nodes: { ...definition.nodes, [id]: node } };
    if (from) connect(from.nodeId, from.portId, id);
    selectedId = id;
    tab = 'node';
    return id;
  }

  function removeItems(nodeIds: string[], edges: { nodeId: string; portId: string }[]) {
    const removed = new Set(nodeIds.filter((id) => id !== definition.start));
    const nodes: FlowDefinition['nodes'] = {};
    for (const [id, source] of Object.entries(definition.nodes)) {
      if (removed.has(id)) continue;
      let node = source;
      for (const port of flowPorts(source)) {
        const edgeRemoved = edges.some((edge) => edge.nodeId === id && edge.portId === port.id);
        if (edgeRemoved || (port.next && removed.has(port.next))) node = connectPort(node, port.id, null);
      }
      nodes[id] = node;
    }
    definition = { ...definition, nodes };
    if (selectedId && removed.has(selectedId)) selectedId = null;
  }

  function selectNode(id: string | null) {
    selectedId = id;
    if (id) tab = 'node';
  }

  /**
   * Guarda con la versión que se abrió, así no pisa un guardado hecho en otra parte (el
   * asistente, otra pestaña, MCP). Con `over`, guarda encima de la versión guardada ahora.
   */
  async function save(over = false) {
    // Un segundo clic mientras guarda mandaría la misma versión y chocaría con el primero.
    if (!flow || saving) return;
    const version = over && stored ? stored.updatedAt : flow.updatedAt;
    // Lo enviado es lo guardado: el servidor recorta el nombre y puede reordenar las claves.
    const sentName = name.trim();
    const sent = definition;
    saving = true;
    let saved: Flow;
    try {
      saved = await api.saveFlow(flowId, { name: sentName, definition: sent, version });
    } catch (error) {
      if (error instanceof ApiError && error.code === 'conflict') {
        // Trae la versión guardada para que aparezca el aviso con las dos opciones. Sin
        // volver al inicio de sesión: así quedan a mano los cambios sin guardar.
        await store.refresh().catch(() => undefined);
        // Hay para elegir solo si lo que se ve es más nuevo que la versión con la que se intentó guardar.
        if (changedOutside && stored && stored.updatedAt > version) {
          store.notify("This flow was saved somewhere else meanwhile, so your changes weren't saved yet. Choose which version to keep.", 'error');
        } else {
          store.notify("This flow was saved somewhere else meanwhile, and the latest version couldn't be loaded. Your changes weren't saved. Copy them or export the flow, then reload the page.", 'error');
        }
      } else {
        store.fail(error);
      }
      saving = false;
      return;
    }
    // Lo guardado vale aunque después falle el refresco: el próximo guardado usa esta versión
    // y la lista de flujos ya la muestra.
    flow = saved;
    store.putFlow(saved);
    if (name.trim() === sentName) name = sentName;
    savedSnapshot = JSON.stringify([sentName, sent]);
    saving = false;
    store.notify('Flow saved.');
    await store.refreshQuietly();
  }

  /** Exporta lo que se ve en el editor, con o sin cambios guardados. */
  function exportCurrent() {
    if (!flow) return;
    const flowName = (readonly ? flow.name : name).trim() || flow.name;
    const text = exportFlow(
      { name: flowName, description: flow.description, definition },
      { api: store.data.apiConnections, ai: store.data.aiConnections },
    );
    downloadText(flowFileName(flowName), text);
    store.notify(dirty ? 'Flow exported, with your unsaved changes.' : 'Flow exported.');
  }

  async function duplicate() {
    const copy = await store.run(() => api.duplicateFlow(flowId), 'Editable copy created.');
    if (copy) router.go(`/flows/${copy.id}`);
  }

  async function remove() {
    const deleted = await store.run(async () => {
      await api.deleteFlow(flowId);
      return true;
    }, 'Flow deleted.');
    confirmingDelete = false;
    if (deleted) {
      router.guard = null; // ya no hay nada que guardar
      router.go('/flows');
    }
  }
</script>

<svelte:window
  onbeforeunload={(event) => {
    if (unsaved) event.preventDefault();
  }}
/>

{#snippet nextSelect(id: string, portId: string, value: string | null, label: string)}
  <Combobox
    value={value ?? ''}
    options={nodeIds.map((target) => ({ value: target, label: summary(target) }))}
    actions={[
      ...(value ? [{ value: '', label: 'No next step' }] : []),
      { value: '__new', label: '+ Create new message' },
      { value: '__api', label: '+ Create new API call' },
      { value: '__ai', label: '+ Create new AI step' },
      { value: '__goto', label: '+ Create go back to start' },
    ]}
    maxVisible={5}
    placeholder="Choose the next step…"
    disabled={readonly}
    ariaLabel={label}
    onchange={(target) => {
      if (target === '__new') addNode('message', { nodeId: id, portId });
      else if (target === '__api') addNode('api', { nodeId: id, portId });
      else if (target === '__ai') addNode('ai', { nodeId: id, portId });
      else if (target === '__goto') addNode('goto', { nodeId: id, portId });
      else connect(id, portId, target || null);
    }}
  />
{/snippet}

{#if !flow}
  <div class="page empty">
    <h2>We couldn't find this flow</h2>
    <p>It may no longer exist, or you may not have permission to view it.</p>
    <a class="btn" href="#/flows">Back to flows</a>
  </div>
{:else}
  <div class="editor">
    <header>
      {#if readonly}
        <h1>{flow.name}</h1>
        {#if isExample}<span class="badge">Read-only example</span>{:else}<span class="badge">Read-only</span>{/if}
      {:else}
        <input class="title" bind:value={name} aria-label="Flow name" />
        {#if dirty}<span class="badge warn">Unsaved</span>{:else}<span class="badge ok">Saved</span>{/if}
      {/if}
      <div class="actions">
        {#if canDuplicate}
          <button class="btn" onclick={duplicate}>{isExample ? 'Copy to my flows' : 'Duplicate'}</button>
        {/if}
        {#if !readonly}
          {#if store.isOwner}<button class="btn" onclick={() => (editingWithAi = true)}>Edit with AI</button>{/if}
          <button class="btn primary" disabled={!dirty || cantSave || changedOutside} onclick={() => save()}>Save</button>
        {/if}
        <MoreMenu>
          <button onclick={exportCurrent}>Export flow</button>
          {#if canDelete}<button onclick={() => (confirmingDelete = true)}>Delete flow</button>{/if}
        </MoreMenu>
      </div>
    </header>

    {#if changedOutside && dirty}
      <div class="outside" role="status">
        <span>This flow was saved somewhere else after you opened it, for example by the assistant or in another tab. Your changes aren't saved yet.</span>
        <button class="btn small" disabled={saving} onclick={loadStored}>Load the saved version</button>
        {#if !readonly}<button class="btn small" disabled={cantSave} onclick={() => save(true)}>Save mine over it</button>{/if}
      </div>
    {/if}

    <div class="workspace">
      <div class="canvas">
        {#if !readonly}
          <div class="add">
            <button class="btn" onclick={() => addNode('message')}>+ Add message</button>
            <button class="btn" onclick={() => addNode('api')}>+ Add API call</button>
            <button class="btn" onclick={() => addNode('ai')}>+ Add AI step</button>
            <button class="btn" onclick={() => addNode('goto')}>+ Add go back to start</button>
          </div>
        {/if}
        <SvelteFlowProvider>
          <FlowCanvas
            {definition}
            {issues}
            {readonly}
            {selectedId}
            {activeId}
            {connections}
            {aiConnections}
            onselect={selectNode}
            onmove={(id, position) => setNode(id, { ...definition.nodes[id], position })}
            onconnectport={connect}
            ondeleteitems={removeItems}
          />
        </SvelteFlowProvider>
      </div>

      <aside>
        <div class="tabs" role="tablist">
          <button role="tab" aria-selected={tab === 'chat'} class:on={tab === 'chat'} onclick={() => (tab = 'chat')}>Test</button>
          <button role="tab" aria-selected={tab === 'node'} class:on={tab === 'node'} onclick={() => (tab = 'node')}>
            Step
            {#if issues.length > 0}<span class="badge danger">{issues.length}</span>{/if}
          </button>
        </div>

        <!-- El chat sigue montado al cambiar de pestaña para no perder la conversación. -->
        <div class="pane" hidden={tab !== 'chat'}>
          <ChatTester {definition} blocked={issues.length > 0} onactive={(id) => (activeId = id)} />
        </div>

        <div class="pane scroll" hidden={tab !== 'node'}>
          {#if selected?.kind === 'api' && selectedId}
            {@const id = selectedId}
            <div class="inspector">
              <label class="field">
                API connection
                <Combobox
                  value={selected.connectionId}
                  options={connections.map((connection) => ({ value: connection.id, label: connection.name }))}
                  placeholder="Choose a connection…"
                  disabled={readonly}
                  onchange={(connectionId) => updateApi(id, { connectionId })}
                />
                {#if connections.length === 0}
                  <span class="hint">{addConnections} &gt; API connections.</span>
                {:else}
                  {@const connection = connections.find((item) => item.id === selected.connectionId)}
                  {#if connection}<span class="hint">{connection.baseUrl}</span>{/if}
                {/if}
              </label>

              <div class="request">
                <label class="field">
                  Method
                  <Combobox
                    value={selected.method}
                    options={[{ value: 'GET', label: 'GET' }, { value: 'POST', label: 'POST' }]}
                    disabled={readonly}
                    onchange={(method) => updateApi(id, { method: method as ApiNode['method'] })}
                  />
                </label>
              </div>
              <label class="field">
                Path
                <textarea
                  rows="2"
                  class="mono"
                  value={selected.path}
                  disabled={readonly}
                  spellcheck="false"
                  placeholder="/properties?zone=&#123;&#123;zone&#125;&#125;"
                  oninput={(event) => updateApi(id, { path: event.currentTarget.value })}
                ></textarea>
                <span class="hint">Use saved answers with {'{{variable}}'}.</span>
              </label>

              {#if selected.method === 'POST'}
                <label class="field">
                  JSON body
                  <textarea
                    rows="4"
                    class="mono"
                    spellcheck="false"
                    value={selected.body}
                    disabled={readonly}
                    oninput={(event) => updateApi(id, { body: event.currentTarget.value })}
                  ></textarea>
                  <span class="hint">Put variables inside quotes: "zone": "{'{{zone}}'}".</span>
                </label>
              {/if}

              <label class="field">
                Save the response as
                <input
                  value={selected.saveAs}
                  disabled={readonly}
                  spellcheck="false"
                  oninput={(event) => updateApi(id, { saveAs: event.currentTarget.value })}
                />
                <span class="hint">Later messages can use {`{{${selected.saveAs || 'response'}.field}}`}.</span>
              </label>

              <label class="field">
                <span>List in the response <span class="hint">(optional)</span></span>
                <input
                  value={selected.listPath}
                  disabled={readonly}
                  spellcheck="false"
                  placeholder="items"
                  oninput={(event) => updateApi(id, { listPath: event.currentTarget.value.trim() })}
                />
                <span class="hint">Where the results are. Use . if the whole response is the list.</span>
              </label>

              {#if selected.listPath}
                <label class="field">
                  How to show each item
                  <textarea
                    rows="3"
                    class="mono"
                    placeholder="&#123;&#123;title&#125;&#125; · &#123;&#123;price&#125;&#125;"
                    value={selected.itemTemplate}
                    disabled={readonly}
                    oninput={(event) => updateApi(id, { itemTemplate: event.currentTarget.value })}
                  ></textarea>
                  <span class="hint">Use the item's fields. Show them with {`{{${selected.saveAs || 'response'}.list}}`} and count them with {`{{${selected.saveAs || 'response'}.count}}`}.</span>
                </label>
                <label class="field">
                  Items to show
                  <input
                    type="number"
                    min="1"
                    max="10"
                    value={selected.maxItems}
                    disabled={readonly}
                    oninput={(event) => updateApi(id, { maxItems: Number(event.currentTarget.value) || 1 })}
                  />
                </label>
              {/if}

              <div class="options">
                <h3>Next step</h3>
                {#each flowPorts(selected) as port (port.id)}
                  <div class="port">
                    <span>{port.label}</span>
                    {@render nextSelect(id, port.id, port.next, `${port.label} next step`)}
                  </div>
                {/each}
              </div>

              <label class="field">
                Sample response for tests
                <textarea
                  rows="6"
                  class="mono"
                  spellcheck="false"
                  placeholder={'{ "items": [] }'}
                  value={selected.sampleResponse}
                  disabled={readonly}
                  oninput={(event) => updateApi(id, { sampleResponse: event.currentTarget.value })}
                ></textarea>
                <span class="hint">The Test tab uses this instead of calling the API.</span>
              </label>

              {#if !readonly && id !== definition.start}
                <button class="btn small danger" onclick={() => removeItems([id], [])}>Delete this step</button>
              {/if}
            </div>
          {:else if selected?.kind === 'ai' && selectedId}
            {@const id = selectedId}
            <div class="inspector">
              <label class="field">
                AI connection
                <Combobox
                  value={selected.connectionId}
                  options={aiConnections.map((connection) => ({ value: connection.id, label: connection.name }))}
                  placeholder="Choose a connection…"
                  disabled={readonly}
                  onchange={(connectionId) => updateAi(id, { connectionId })}
                />
                {#if aiConnections.length === 0}
                  <span class="hint">{addConnections} &gt; AI connections.</span>
                {:else}
                  {@const connection = aiConnections.find((item) => item.id === selected.connectionId)}
                  {#if connection}<span class="hint">{connection.model}</span>{/if}
                {/if}
              </label>

              <label class="field">
                First message
                <textarea
                  rows="3"
                  value={selected.message}
                  disabled={readonly}
                  maxlength={MAX_MESSAGE_LENGTH}
                  placeholder="Ask me anything about our products."
                  oninput={(event) => updateAi(id, { message: event.currentTarget.value })}
                ></textarea>
                <span class="hint">Sent when the conversation gets here. Then the AI answers each message.</span>
              </label>

              <label class="field">
                <span>Instructions <span class="hint">(optional)</span></span>
                <textarea
                  rows="4"
                  value={selected.instructions}
                  disabled={readonly}
                  maxlength={MAX_INSTRUCTIONS_LENGTH}
                  placeholder="Answer briefly and kindly. Don't promise discounts."
                  oninput={(event) => updateAi(id, { instructions: event.currentTarget.value })}
                ></textarea>
                <span class="hint">How the AI should answer.</span>
              </label>

              <label class="field">
                <span>Information for the AI <span class="hint">(optional)</span></span>
                <textarea
                  rows="8"
                  value={selected.knowledge}
                  disabled={readonly}
                  maxlength={MAX_KNOWLEDGE_LENGTH}
                  placeholder="Opening hours, prices, shipping, returns…"
                  oninput={(event) => updateAi(id, { knowledge: event.currentTarget.value })}
                ></textarea>
                <span class="hint">The AI answers only with this, the flow's messages, and what the contact already told the bot.</span>
              </label>

              <div class="options">
                <h3>Ways out</h3>
                <p class="hint">The contact can pick one by number, or ask for it in their own words and the AI picks it.</p>
                {#each selected.options as option, index (index)}
                  <div class="option">
                    <div class="option-head">
                      <input
                        value={option.label}
                        disabled={readonly}
                        placeholder="Talk to a person"
                        aria-label={`Way out ${index + 1} text`}
                        oninput={(event) => updateAiOption(id, index, event.currentTarget.value)}
                      />
                      {#if !readonly}
                        <button
                          class="btn small ghost"
                          aria-label={`Remove way out ${index + 1}`}
                          onclick={() => updateAi(id, { options: selected.options.filter((_, i) => i !== index) })}
                        >✕</button>
                      {/if}
                    </div>
                    {@render nextSelect(id, `opt-${index}`, option.next, `Way out ${index + 1} next step`)}
                  </div>
                {/each}
                {#if !readonly}
                  <button class="btn small" onclick={() => updateAi(id, { options: [...selected.options, { label: '', next: null }] })}>+ Add way out</button>
                {/if}
              </div>

              <div class="options">
                <h3>If the AI doesn't answer</h3>
                {@render nextSelect(id, 'onError', selected.onError, 'Next step if the AI fails')}
              </div>

              {#if !readonly && id !== definition.start}
                <button class="btn small danger" onclick={() => removeItems([id], [])}>Delete this step</button>
              {/if}
            </div>
          {:else if selected?.kind === 'goto' && selectedId}
            {@const id = selectedId}
            <div class="inspector">
              <label class="field">
                What happens
                <Combobox
                  value={selected.mode}
                  options={GOTO_MODES}
                  disabled={readonly}
                  onchange={(mode) => updateGoto(id, { mode: mode as GotoNode['mode'] })}
                />
                <span class="hint">
                  {selected.mode === 'restart'
                    ? 'Forgets what the contact answered and sends the start message again, as in a new conversation.'
                    : 'Sends the start message again. Answers saved so far, like {{variables}}, can still be used.'}
                </span>
              </label>

              <label class="field">
                <span>Message <span class="hint">(optional)</span></span>
                <textarea
                  rows="3"
                  value={selected.message}
                  disabled={readonly}
                  maxlength={MAX_MESSAGE_LENGTH}
                  placeholder="Sure, let's go back to the main menu."
                  oninput={(event) => updateGoto(id, { message: event.currentTarget.value })}
                ></textarea>
                <span class="hint">Sent before the start message. Use saved values with {'{{variable}}'}.</span>
              </label>

              <p class="hint">To go back to another step, connect an option straight to that step. The canvas marks those exits with ↩.</p>

              {#if !readonly && id !== definition.start}
                <button class="btn small danger" onclick={() => removeItems([id], [])}>Delete this step</button>
              {/if}
            </div>
          {:else if selected && selected.kind !== 'api' && selected.kind !== 'ai' && selected.kind !== 'goto' && selectedId}
            {@const id = selectedId}
            {@const after = afterOf(selected)}
            <div class="inspector">
              <label class="field">
                {id === definition.start ? 'Start message' : 'Message'}
                <textarea
                  rows="5"
                  value={selected.message}
                  disabled={readonly}
                  maxlength={MAX_MESSAGE_LENGTH}
                  oninput={(event) => updateMessage(id, { message: event.currentTarget.value })}
                ></textarea>
                <span class="hint">Use saved values with {'{{variable}}'}.</span>
              </label>

              {#if id !== definition.start}
                <label class="field">
                  After this message
                  <Combobox
                    value={after}
                    options={AFTER_OPTIONS}
                    disabled={readonly}
                    onchange={(next) => setAfter(id, next as AfterMessage)}
                  />
                  {#if after === 'handoff'}
                    <span class="hint">The bot stops answering and the conversation shows as waiting for an agent.</span>
                  {/if}
                </label>
              {/if}

              {#if after === 'options' || after === 'text'}
                <label class="field">
                  <span>Save the answer as {#if after === 'options'}<span class="hint">(optional)</span>{/if}</span>
                  <input
                    value={selected.saveAs ?? ''}
                    disabled={readonly}
                    spellcheck="false"
                    placeholder="zone"
                    oninput={(event) => updateMessage(id, { saveAs: event.currentTarget.value.trim() || undefined })}
                  />
                </label>
              {/if}

              {#if after === 'text' && selected.freeText}
                <div class="options">
                  <h3>Next step</h3>
                  {@render nextSelect(id, 'text', selected.freeText.next, 'Next step after the answer')}
                </div>
              {/if}

              {#if id === definition.start || after === 'options'}
                  <div class="options">
                    <h3>Options</h3>
                    {#if selected.options.length === 0}
                      <p class="hint">The start message needs at least one option.</p>
                    {/if}
                    {#each selected.options as option, index (index)}
                      <div class="option">
                        <div class="option-head">
                          <input
                            value={option.label}
                            disabled={readonly}
                            placeholder={`Option ${index + 1} text`}
                            aria-label={`Option ${index + 1} text`}
                            oninput={(event) => updateOption(id, index, { label: event.currentTarget.value })}
                          />
                          {#if !readonly}
                            <button
                              class="btn small ghost"
                              aria-label={`Remove option ${index + 1}`}
                              onclick={() => updateMessage(id, { options: selected.options.filter((_, i) => i !== index) })}
                            >✕</button>
                          {/if}
                        </div>
                        {#if selected.saveAs}
                          <input
                            value={option.value ?? ''}
                            disabled={readonly}
                            spellcheck="false"
                            placeholder="Value to save (defaults to the text)"
                            aria-label={`Option ${index + 1} value`}
                            oninput={(event) => updateOption(id, index, { value: event.currentTarget.value || undefined })}
                          />
                        {/if}
                        {@render nextSelect(id, `opt-${index}`, option.next, `Option ${index + 1} reply`)}
                      </div>
                    {/each}
                    {#if !readonly}
                      <button
                        class="btn small"
                        onclick={() => updateMessage(id, { options: [...selected.options, { label: '', next: null }] })}
                      >+ Add option</button>
                    {/if}
                  </div>
              {/if}

              {#if !readonly && id !== definition.start}
                <button class="btn small danger" onclick={() => removeItems([id], [])}>Delete this message</button>
              {/if}
            </div>
          {:else}
            <p class="pick">Select a step on the canvas to {readonly ? 'see its details' : 'edit it'}.</p>
          {/if}

          {#if issues.length > 0}
            <div class="issues">
              <h3>Fix these to save and test</h3>
              <ul>
                {#each issues as issue, index (index)}
                  <li>
                    {#if issue.nodeId}
                      <button onclick={() => selectNode(issue.nodeId)}>{issue.message}</button>
                    {:else}
                      {issue.message}
                    {/if}
                  </li>
                {/each}
              </ul>
            </div>
          {/if}
        </div>
      </aside>
    </div>
  </div>
{/if}

{#if editingWithAi}
  <FlowAssistant
    editing={{ definition }}
    onclose={() => (editingWithAi = false)}
    onapply={(next) => {
      definition = next;
      if (selectedId && !next.nodes[selectedId]) selectedId = null;
      if (activeId && !next.nodes[activeId]) activeId = null;
    }}
  />
{/if}

{#if confirmingDelete && flow}
  <Modal title="Delete flow" onclose={() => (confirmingDelete = false)}>
    {#if botUsing}
      <p class="notice warn">This flow can't be deleted because “{botUsing.name}” uses it. Connect that bot to another flow first.</p>
    {:else}
      <p>You're about to delete “{flow.name}”. This can't be undone.</p>
    {/if}
    {#snippet actions()}
      <button type="button" class="btn" onclick={() => (confirmingDelete = false)}>Cancel</button>
      <button type="submit" class="btn danger" disabled={!!botUsing} onclick={remove}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .editor { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .outside { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; padding: 0.55rem 1rem; background: var(--warn-soft); color: var(--warn-text); border-bottom: 1px solid var(--line); font-size: 0.85rem; }
  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem;
    padding: 0.7rem 1rem;
    background: var(--surface);
    border-bottom: 1px solid var(--line);
  }
  header h1 { font-size: 1rem; }
  .title { width: min(320px, 100%); flex: 0 1 320px; font-weight: 550; }
  .actions { margin-left: auto; display: flex; flex-wrap: wrap; gap: 0.4rem; }
  .workspace { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(0, 1fr) 360px; }
  .canvas { position: relative; min-height: 0; }
  .add { position: absolute; top: 0.8rem; left: 0.8rem; z-index: 5; display: flex; flex-wrap: wrap; gap: 0.4rem; }
  .add .btn { box-shadow: var(--shadow); }
  .request { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.5rem; }
  .mono { font-family: ui-monospace, 'Cascadia Code', monospace; font-size: 0.8rem; }
  .port { display: grid; gap: 0.25rem; width: 100%; font-size: 0.82rem; font-weight: 500; }
  aside { display: flex; flex-direction: column; min-height: 0; background: var(--surface); border-left: 1px solid var(--line); }
  .tabs { display: flex; border-bottom: 1px solid var(--line); }
  .tabs button {
    flex: 1;
    display: inline-flex;
    justify-content: center;
    align-items: center;
    gap: 0.4rem;
    padding: 0.65rem;
    font: 500 0.875rem var(--body);
    background: none;
    border: 0;
    border-bottom: 2px solid transparent;
    color: var(--text-2);
    cursor: pointer;
  }
  .tabs button.on { color: var(--text); border-bottom-color: var(--accent); }
  .pane { flex: 1; min-height: 0; }
  .pane[hidden] { display: none; }
  .scroll { overflow-y: auto; }
  .inspector { display: grid; gap: 1rem; padding: 1rem; }
  .options { display: grid; gap: 0.6rem; justify-items: start; }
  .option { display: grid; gap: 0.35rem; width: 100%; padding: 0.6rem; border: 1px solid var(--line); border-radius: 8px; background: var(--bg); }
  .option-head { display: flex; gap: 0.25rem; align-items: center; }
  .inspector > .danger { justify-self: start; }
  .pick { padding: 1.5rem 1rem; color: var(--text-2); text-align: center; }
  .issues { margin: 0 1rem 1rem; padding: 0.75rem; border-radius: 8px; background: var(--danger-soft); color: var(--danger); }
  .issues ul { margin: 0.4rem 0 0; padding-left: 1.1rem; font-size: 0.85rem; }
  .issues button { background: none; border: 0; padding: 0; font: inherit; color: inherit; text-align: left; text-decoration: underline; cursor: pointer; }

  @media (max-width: 960px) {
    .editor { height: auto; min-height: 100%; }
    .workspace { grid-template-columns: minmax(0, 1fr); }
    .canvas { height: 55dvh; min-height: 340px; }
    aside { border-left: 0; border-top: 1px solid var(--line); min-height: 460px; }
    .actions { margin-left: 0; }
  }
</style>
