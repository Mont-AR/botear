<script lang="ts" module>
  import type { FlowPort } from '../flow';

  export type FlowNodeData = {
    title: string;
    text: string;
    /** Va en letra de código: es una ruta, no un mensaje. */
    isRequest: boolean;
    /** Paso que responde con un modelo de IA. */
    isAi?: boolean;
    note: string | null;
    ports: FlowPort[];
    isStart: boolean;
    active: boolean;
    issueCount: number;
  };
</script>

<script lang="ts">
  import { Handle, Position, useUpdateNodeInternals, type Node, type NodeProps } from '@xyflow/svelte';
  import { untrack } from 'svelte';

  let { id, data, selected }: NodeProps<Node<FlowNodeData>> = $props();

  const updateInternals = useUpdateNodeInternals();
  const portKey = $derived(data.ports.map((port) => port.id).join());
  // Solo al cambiar las salidas: hacerlo al montar adelanta `fitView`, que
  // encuadraría únicamente los nodos medidos hasta ese momento.
  let previousKey = untrack(() => portKey);
  $effect(() => {
    if (portKey === previousKey) return;
    previousKey = portKey;
    updateInternals(id);
  });
</script>

<article class:selected class:start={data.isStart} class:request={data.isRequest} class:ai={data.isAi} class:active={data.active} class:bad={data.issueCount > 0}>
  {#if !data.isStart}
    <Handle type="target" position={Position.Left} />
  {/if}
  <header>
    <span>{data.title}</span>
    {#if data.issueCount > 0}<b>{data.issueCount} {data.issueCount === 1 ? 'issue' : 'issues'}</b>{/if}
  </header>
  <p class:placeholder={!data.text.trim()} class:code={data.isRequest}>{data.text.trim() || 'No message'}</p>
  {#if data.note}<p class="note">{data.note}</p>{/if}
  {#if data.ports.length > 0}
    <ul>
      {#each data.ports as port, index (port.id)}
        <li class:loose={!port.next}>
          <span>{port.id.startsWith('opt-') ? `${index + 1}. ` : ''}{port.label}</span>
          <Handle type="source" position={Position.Right} id={port.id} />
        </li>
      {/each}
    </ul>
  {/if}
</article>

<style>
  article {
    width: 260px;
    background: var(--surface);
    border: 1px solid var(--line-strong);
    border-radius: 12px;
    box-shadow: var(--shadow);
    font-size: 0.82rem;
    transition: box-shadow 0.15s;
  }
  article.selected { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-soft), var(--shadow); }
  article.bad { border-color: var(--danger); }
  article.active { box-shadow: 0 0 0 3px var(--warn), var(--shadow); }
  header {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.4rem 0.7rem;
    font-size: 0.7rem;
    font-weight: 550;
    color: var(--text-2);
    background: var(--surface-2);
    border-radius: 10px 10px 0 0;
  }
  header b { color: var(--danger);  }
  .start header { background: var(--accent); color: var(--on-accent); }
  .start header b { color: #ffd6ea; }
  .request header { background: var(--selected); color: var(--selected-text); }
  .ai header { background: var(--accent-soft); color: var(--accent); }
  .ai.start header { background: var(--accent); color: var(--on-accent); }
  p.code { font: 0.74rem/1.45 ui-monospace, 'Cascadia Code', monospace; word-break: break-all; }
  p.note { padding: 0 0.7rem 0.55rem; font-size: 0.74rem; color: var(--selected-text); font-weight: 500; }
  p {
    padding: 0.55rem 0.7rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  p.placeholder { color: var(--danger); font-style: italic; }
  ul { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--line); }
  li { position: relative; padding: 0.35rem 1rem 0.35rem 0.7rem; font-weight: 550; overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--line); }
  li.loose { color: var(--danger); }
</style>
