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

/**
 * Completa los campos opcionales que faltan en cada paso. El contrato y el servicio de flujos
 * aceptan pasos sin, por ejemplo, `body` en un GET, y pueden llegar por la API o al importar.
 * `maxItems` queda en 1, que es lo que muestra el motor cuando falta.
 */
export function normalizeDefinition(definition: FlowDefinition): FlowDefinition {
  const nodes: Record<string, FlowNode> = {};
  for (const [id, node] of Object.entries(definition.nodes ?? {})) nodes[id] = normalizeNode(node);
  return { ...definition, nodes };
}

function normalizeNode(node: FlowNode): FlowNode {
  const position = node.position ?? { x: 0, y: 0 };
  if (node.kind === 'api') {
    return {
      ...node,
      connectionId: node.connectionId ?? '',
      method: node.method ?? 'GET',
      path: node.path ?? '',
      body: node.body ?? '',
      saveAs: node.saveAs ?? '',
      listPath: node.listPath ?? '',
      itemTemplate: node.itemTemplate ?? '',
      maxItems: node.maxItems ?? 1,
      sampleResponse: node.sampleResponse ?? '',
      onSuccess: node.onSuccess ?? null,
      onEmpty: node.onEmpty ?? null,
      onError: node.onError ?? null,
      position,
    };
  }
  const options = (node.options ?? []).map((option) => ({ ...option, label: option.label ?? '', next: option.next ?? null }));
  if (node.kind === 'ai') {
    return {
      ...node,
      connectionId: node.connectionId ?? '',
      message: node.message ?? '',
      instructions: node.instructions ?? '',
      knowledge: node.knowledge ?? '',
      options,
      onError: node.onError ?? null,
      position,
    };
  }
  return { ...node, message: node.message ?? '', options, position };
}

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
