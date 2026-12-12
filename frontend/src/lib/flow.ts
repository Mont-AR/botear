// Salidas de cada paso de un flujo. El lienzo, el editor y el motor las leen de acá.
import type { FlowNode } from './types';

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
