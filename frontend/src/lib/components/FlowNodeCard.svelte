<script lang="ts" module>
  import type { FlowPort as Port } from '../flow';

  /** Una salida. `back` marca las que vuelven al inicio (sin línea) o a un paso anterior. */
  export type FlowPort = Port & { back?: 'start' | 'step' };

  export type FlowNodeData = {
    title: string;
    text: string;
    /** Lo que se muestra si el texto está vacío y no falta nada. Sin esto, falta el mensaje. */
    emptyText?: string;
    /** Vuelve al inicio: no tiene salidas, va siempre al inicio. */
    isGoto?: boolean;
    /** Marca de adónde va una vuelta al inicio. */
    jump?: string;
    /** Va en letra de código: es una ruta, no un mensaje. */
    isRequest: boolean;
    /** Paso que responde con un modelo de IA. */
    isAi?: boolean;
    note: string | null;
    ports: FlowPort[];
    isStart: boolean;
    active: boolean;
    issueCount: number;
    /** Desconecta una salida que va al inicio, que no tiene línea en el lienzo. */
    ondisconnect?: (portId: string) => void;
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

<article class:selected class:start={data.isStart} class:request={data.isRequest} class:ai={data.isAi} class:goto={data.isGoto} class:active={data.active} class:bad={data.issueCount > 0}>
  {#if !data.isStart}
    <Handle type="target" position={Position.Left} />
  {/if}
  <header>
    <span>{data.title}</span>
    {#if data.issueCount > 0}<b>{data.issueCount} {data.issueCount === 1 ? 'issue' : 'issues'}</b>{/if}
  </header>
  {#if !data.text.trim() && data.emptyText}
    <p class="muted">{data.emptyText}</p>
  {:else}
    <p class:placeholder={!data.text.trim()} class:code={data.isRequest}>{data.text.trim() || 'No message'}</p>
  {/if}
  {#if data.note}<p class="note">{data.note}</p>{/if}
  {#if data.ports.length > 0}
    <ul>
      {#each data.ports as port, index (port.id)}
        <li class:loose={!port.next} class:to-start={port.back === 'start'}>
          <span>{port.id.startsWith('opt-') ? `${index + 1}. ` : ''}{port.label}</span>
          {#if port.back === 'start'}
            <span class="back" title="Goes back to the start step">
              ↩ Start
              {#if data.ondisconnect}
                <button
                  class="nodrag unlink"
                  aria-label={`Disconnect “${port.label}” from the start`}
                  title="Disconnect"
                  onclick={(event) => {
                    event.stopPropagation();
                    data.ondisconnect?.(port.id);
                  }}>✕</button
                >
              {/if}
            </span>
          {:else if port.back === 'step'}
            <span class="back step" title="Goes back to an earlier step">↩ Back</span>
          {/if}
          <Handle type="source" position={Position.Right} id={port.id} />
        </li>
      {/each}
    </ul>
  {/if}
  {#if data.jump}
    <ul>
      <li class="to-start"><span class="back" title="Always goes to the start step">{data.jump}</span></li>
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
  .goto { border-style: dashed; border-color: var(--accent); }
  .goto header { background: var(--accent-soft); color: var(--accent); }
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
  p.muted { color: var(--text-2); font-style: italic; }
  ul { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--line); }
  li { position: relative; padding: 0.35rem 1rem 0.35rem 0.7rem; font-weight: 550; overflow-wrap: anywhere; }
  li + li { border-top: 1px solid var(--line); }
  li.loose { color: var(--danger); }
  li { display: flex; align-items: center; justify-content: space-between; gap: 0.4rem; }
  /* Mismo color que el encabezado del inicio: la salida termina ahí aunque no haya línea. */
  .back {
    flex: none;
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    font-size: 0.68rem;
    font-weight: 600;
    background: var(--accent);
    color: var(--on-accent);
    white-space: nowrap;
  }
  .back.step { background: var(--accent-soft); color: var(--accent); }
  .unlink {
    margin-left: 0.15rem;
    padding: 0 0.15rem;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    cursor: pointer;
    opacity: 0.75;
  }
  .unlink:hover { opacity: 1; }
  li.to-start :global(.svelte-flow__handle) { background: var(--accent); border-color: var(--accent); }
</style>
