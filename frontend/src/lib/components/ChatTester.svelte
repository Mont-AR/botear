<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { api } from '../api';
  import { REAL_API } from '../config';
  import type { ApiTestMode, FlowDefinition, SimulationState } from '../types';
  import Combobox from './Combobox.svelte';

  let {
    definition,
    blocked,
    onactive,
  }: {
    definition: FlowDefinition;
    blocked: boolean;
    onactive: (nodeId: string | null) => void;
  } = $props();

  interface Line {
    id: number;
    from: 'bot' | 'user' | 'system';
    text: string;
  }

  let lines = $state<Line[]>([]);
  let options = $state<string[]>([]);
  let input = $state('');
  let simState: SimulationState = { nodeId: null };
  let apiMode = $state<ApiTestMode>('sample');
  let thread = $state<HTMLDivElement>();
  let waiting = $state(false);
  let nextLine = 0;
  let runId = 0;

  // Mover un nodo no cambia cómo responde el flujo, así que no reinicia el chat.
  const signature = $derived(
    JSON.stringify([
      definition.start,
      Object.entries(definition.nodes).map(([id, { position: _position, ...node }]) => [id, node]),
    ]),
  );
  const usesApi = $derived(Object.values(definition.nodes).some((node) => node.kind === 'api'));
  const usesAi = $derived(Object.values(definition.nodes).some((node) => node.kind === 'ai'));

  async function exchange(text: string | null) {
    const run = runId;
    if (text !== null) lines.push({ id: nextLine++, from: 'user', text });
    waiting = true;
    await tick();
    thread?.scrollTo({ top: thread.scrollHeight });
    let result;
    try {
      result = await api.simulate(definition, simState, text ?? '', apiMode);
    } catch (error) {
      if (run !== runId) return;
      waiting = false;
      lines.push({ id: nextLine++, from: 'system', text: error instanceof Error ? error.message : 'The test failed.' });
      return;
    }
    if (run !== runId) return;
    waiting = false;
    simState = result.state;
    options = result.options;
    onactive(result.state.nodeId);
    for (const call of result.trace) {
      // Las líneas de la IA y de las vueltas al inicio ya dicen qué son; el resto son llamadas a APIs.
      const labeled = call.startsWith('AI →') || call.startsWith('↩') || call.startsWith('↺');
      lines.push({ id: nextLine++, from: 'system', text: labeled ? call : `API call: ${call}` });
    }
    for (const reply of result.replies) lines.push({ id: nextLine++, from: 'bot', text: reply });
    if (result.handoff) {
      lines.push({ id: nextLine++, from: 'system', text: 'Handed off. A real bot stops answering until an agent hands the conversation back.' });
    }
    await tick();
    thread?.scrollTo({ top: thread.scrollHeight });
  }

  function restart() {
    runId++;
    waiting = false;
    lines = [];
    options = [];
    simState = { nodeId: null };
    onactive(null);
    if (!blocked) void exchange(null);
  }

  $effect(() => {
    void signature;
    void blocked;
    untrack(restart);
  });

  function send(text: string) {
    if (!text.trim() || waiting) return;
    input = '';
    void exchange(text.trim());
  }
</script>

<div class="tester">
  <div class="head">
    <span class="badge ok"><span class="dot"></span>Not connected to any service</span>
    <button class="btn small ghost" onclick={restart} disabled={blocked}>Restart</button>
  </div>

  {#if usesApi && !blocked}
    <label class="mode">
      API result
      <Combobox
        bind:value={apiMode}
        ariaLabel="API result in this test"
        options={[
          { value: 'sample', label: 'Sample response' },
          { value: 'empty', label: 'No results' },
          { value: 'error', label: 'Failure' },
        ]}
      />
      <span class="hint">Tests never call the API.{#if usesAi} Failure also makes AI steps fail.{/if}</span>
    </label>
  {/if}
  {#if usesAi && !blocked}
    <p class="hint ai-note">
      {#if REAL_API}
        AI steps answer with the real model, and your provider bills each answer.
      {:else}
        In the demo, AI steps give a sample answer.
      {/if}
    </p>
  {/if}

  {#if blocked}
    <div class="blocked">
      <h3>There are issues to fix</h3>
      <p>Fix the flow's issues to test it.</p>
    </div>
  {:else}
    <div class="thread" bind:this={thread} aria-live="polite" data-testid="chat-thread">
      {#each lines as line (line.id)}
        <div class="bubble {line.from}">{line.text}</div>
      {/each}
      {#if waiting}<div class="bubble bot typing" aria-label="The bot is answering">…</div>{/if}
    </div>

    {#if options.length > 0}
      <div class="quick">
        {#each options as option, index (index)}
          <button class="btn small" disabled={waiting} onclick={() => send(option)}>{option}</button>
        {/each}
      </div>
    {/if}

    <form
      onsubmit={(event) => {
        event.preventDefault();
        send(input);
      }}
    >
      <input bind:value={input} placeholder="Write as if you were the contact" aria-label="Test message" />
      <button class="btn primary" disabled={!input.trim() || waiting}>Send</button>
    </form>
  {/if}
</div>

<style>
  .tester { display: flex; flex-direction: column; height: 100%; min-height: 0; }
  .head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; padding: 0.7rem 0.85rem; }
  .thread {
    flex: 1;
    min-height: 180px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.85rem;
    background: var(--surface-2);
  }
  .bubble {
    max-width: 88%;
    padding: 0.5rem 0.7rem;
    border-radius: 10px;
    font-size: 0.88rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--surface);
    align-self: flex-start;
    box-shadow: 0 1px 1px rgb(13 10 61 / 10%);
  }
  .bubble.system {
    align-self: center;
    max-width: 100%;
    background: transparent;
    box-shadow: none;
    padding: 0.1rem 0.3rem;
    font-size: 0.76rem;
    color: var(--text-2);
    text-align: center;
  }
  .mode { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 0.2rem 0.5rem; padding: 0 0.85rem 0.6rem; font-size: 0.8rem; font-weight: 500; }
  .mode .hint { grid-column: 1 / -1; }
  .bubble.user { align-self: flex-end; background: var(--bubble-out); }
  .bubble.typing { color: var(--text-2); }
  .ai-note { margin: 0; padding: 0 0.85rem 0.6rem; font-size: 0.78rem; }
  .quick { display: flex; flex-wrap: wrap; gap: 0.35rem; padding: 0.6rem 0.85rem 0; }
  form { display: flex; gap: 0.4rem; padding: 0.7rem 0.85rem; }
  .blocked { display: grid; gap: 0.3rem; padding: 2rem 1.2rem; text-align: center; color: var(--text-2); }
  .blocked h3 { color: var(--text); }
</style>
