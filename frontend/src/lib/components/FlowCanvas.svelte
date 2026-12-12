<script lang="ts">
  import {
    Background,
    Controls,
    MarkerType,
    SvelteFlow,
    type Connection,
    type Edge,
    type Node,
  } from '@xyflow/svelte';
  import { untrack } from 'svelte';
  import { flowPorts } from '../flow';
  import type { AiConnection, ApiConnection, FlowDefinition, FlowIssue, FlowNode } from '../types';
  import FlowNodeCard, { type FlowNodeData } from './FlowNodeCard.svelte';

  let {
    definition,
    issues,
    readonly,
    selectedId,
    activeId,
    onselect,
    onmove,
    onconnectport,
    ondeleteitems,
    connections,
    aiConnections,
  }: {
    definition: FlowDefinition;
    issues: FlowIssue[];
    readonly: boolean;
    selectedId: string | null;
    activeId: string | null;
    onselect: (id: string | null) => void;
    onmove: (id: string, position: { x: number; y: number }) => void;
    onconnectport: (nodeId: string, portId: string, target: string) => void;
    ondeleteitems: (nodeIds: string[], edges: { nodeId: string; portId: string }[]) => void;
    connections: ApiConnection[];
    aiConnections: AiConnection[];
  } = $props();

  const nodeTypes = { message: FlowNodeCard };

  function describe(id: string, node: FlowNode) {
    if (node.kind === 'api') {
      const connection = connections.find((item) => item.id === node.connectionId);
      return {
        title: connection ? `API call · ${connection.name}` : 'API call',
        text: `${node.method} ${node.path}`,
        isRequest: true,
        note: null,
      };
    }
    if (node.kind === 'ai') {
      const connection = aiConnections.find((item) => item.id === node.connectionId);
      return {
        title: `${id === definition.start ? 'Start · ' : ''}AI${connection ? ` · ${connection.name}` : ''}`,
        text: node.message,
        isRequest: false,
        isAi: true,
        note: node.knowledge.trim() ? 'Answers with your information' : 'Answers with the AI',
      };
    }
    const isStart = id === definition.start;
    const ends = node.options.length === 0 && !node.freeText;
    return {
      title: isStart ? 'Start' : node.handoff ? 'Hand off' : ends ? 'End' : node.freeText ? 'Question' : 'Message',
      text: node.message,
      isRequest: false,
      note: node.handoff ? 'Then waits for an agent' : node.saveAs ? `Saves the answer as ${node.saveAs}` : null,
    };
  }

  // La definición es la única fuente de verdad: el lienzo se deriva de ella.
  function buildNodes(previous: Node<FlowNodeData>[]): Node<FlowNodeData>[] {
    return Object.entries(definition.nodes).map(([id, node]) => ({
      ...previous.find((item) => item.id === id),
      id,
      type: 'message',
      position: node.position,
      selected: id === selectedId,
      deletable: !readonly && id !== definition.start,
      data: {
        ...describe(id, node),
        ports: flowPorts(node),
        isStart: id === definition.start,
        active: id === activeId,
        issueCount: issues.filter((issue) => issue.nodeId === id).length,
      },
    }));
  }

  function buildEdges(): Edge[] {
    return Object.entries(definition.nodes).flatMap(([id, node]) =>
      flowPorts(node).flatMap((port) =>
        port.next && definition.nodes[port.next]
          ? [
              {
                id: `${id}:${port.id}`,
                source: id,
                sourceHandle: port.id,
                target: port.next,
                deletable: !readonly,
                markerEnd: { type: MarkerType.ArrowClosed },
              },
            ]
          : [],
      ),
    );
  }

  // Se arman desde el primer render para que `fitView` encuadre todo el flujo.
  let nodes = $state.raw<Node<FlowNodeData>[]>(untrack(() => buildNodes([])));
  let edges = $state.raw<Edge[]>(untrack(buildEdges));

  $effect(() => {
    const previous = untrack(() => nodes);
    nodes = buildNodes(previous);
    edges = buildEdges();
  });

  function handleConnect(connection: Connection) {
    onconnectport(connection.source, connection.sourceHandle ?? '', connection.target);
  }
</script>

<SvelteFlow
  colorMode="light"
  bind:nodes
  bind:edges
  {nodeTypes}
  fitView
  fitViewOptions={{ padding: 0.15, maxZoom: 1 }}
  minZoom={0.25}
  nodesDraggable={!readonly}
  nodesConnectable={!readonly}
  deleteKey={['Delete', 'Backspace']}
  onnodeclick={({ node }) => onselect(node.id)}
  onpaneclick={() => onselect(null)}
  onnodedragstop={({ targetNode }) => {
    if (targetNode) onmove(targetNode.id, targetNode.position);
  }}
  onconnect={handleConnect}
  ondelete={({ nodes: removedNodes, edges: removedEdges }) =>
    ondeleteitems(
      removedNodes.map((node) => node.id),
      removedEdges.map((edge) => ({ nodeId: edge.source, portId: edge.sourceHandle ?? '' })),
    )}
>
  <Background gap={22} />
  <Controls showLock={false} />
</SvelteFlow>
