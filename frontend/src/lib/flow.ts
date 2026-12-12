// Salidas de cada paso de un flujo. El lienzo, el editor y el motor las leen de acá.
import type { FlowDefinition, FlowNode } from './types';

export interface FlowPort {
  id: string;
  label: string;
  next: string | null;
}

export function flowPorts(node: FlowNode): FlowPort[] {
  if (node.kind === 'api') {
    return [
      { id: 'onSuccess', label: node.listPath ? 'Results found' : 'Success', next: node.onSuccess },
      ...(node.listPath ? [{ id: 'onEmpty', label: 'No results', next: node.onEmpty }] : []),
      { id: 'onError', label: 'Failed', next: node.onError },
    ];
  }
  if (node.kind !== 'ai' && node.freeText) return [{ id: 'text', label: 'Any answer', next: node.freeText.next }];
  const options = node.options.map((option, index) => ({
    id: `opt-${index}`,
    label: option.label.trim() || 'No text',
    next: option.next,
  }));
  return node.kind === 'ai' ? [...options, { id: 'onError', label: 'Failed', next: node.onError }] : options;
}

export function connectPort(node: FlowNode, portId: string, next: string | null): FlowNode {
  if (node.kind === 'api') {
    return portId === 'onSuccess' || portId === 'onEmpty' || portId === 'onError' ? { ...node, [portId]: next } : node;
  }
  if (node.kind === 'ai' && portId === 'onError') return { ...node, onError: next };
  if (node.kind !== 'ai' && portId === 'text') return { ...node, freeText: { next } };
  const target = Number(portId.replace('opt-', ''));
  return { ...node, options: node.options.map((option, index) => (index === target ? { ...option, next } : option)) };
}

export const newApiNode = (position: FlowNode['position']): FlowNode => ({
  kind: 'api',
  connectionId: '',
  method: 'GET',
  path: '/',
  body: '',
  saveAs: 'response',
  listPath: '',
  itemTemplate: '',
  maxItems: 5,
  sampleResponse: '',
  onSuccess: null,
  onEmpty: null,
  onError: null,
  position,
});

export const newAiNode = (position: FlowNode['position']): FlowNode => ({
  kind: 'ai',
  connectionId: '',
  message: '',
  instructions: '',
  knowledge: '',
  options: [],
  onError: null,
  position,
});

/** Un paso del flujo tal como se resume en la vista previa de la IA. */
export interface FlowPreviewStep {
  id: string;
  kind: 'message' | 'ai' | 'api';
  text: string;
  exits: string[];
  handoff: boolean;
}

/** Recorre el flujo desde el inicio, como lo leería alguien, y deja al final lo que no se alcanza. */
export function previewSteps(definition: FlowDefinition): FlowPreviewStep[] {
  const order: string[] = [];
  const seen = new Set<string>();
  const visit = (id: string | null) => {
    if (!id || seen.has(id) || !definition.nodes[id]) return;
    seen.add(id);
    order.push(id);
  };
  visit(definition.start);
  for (let i = 0; i < order.length; i++) {
    for (const port of flowPorts(definition.nodes[order[i]])) visit(port.next);
  }
  for (const id of Object.keys(definition.nodes).sort()) visit(id);
  return order.map((id) => {
    const node = definition.nodes[id];
    const exits = flowPorts(node).map((port) => {
      const target = port.next && definition.nodes[port.next] ? port.next : null;
      return target ? `${port.label} → ${target}` : `${port.label} → (nothing)`;
    });
    if (node.kind === 'api') return { id, kind: 'api', text: `${node.method} ${node.path}`, exits, handoff: false };
    return { id, kind: node.kind === 'ai' ? 'ai' : 'message', text: node.message, exits, handoff: node.kind !== 'ai' && !!node.handoff };
  });
}
