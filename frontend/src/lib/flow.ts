// Salidas de cada paso de un flujo. El lienzo, el editor y el motor las leen de acá.
import type { FlowDefinition, FlowNode } from './types';

export interface FlowPort {
  id: string;
  label: string;
  next: string | null;
}

export function flowPorts(node: FlowNode): FlowPort[] {
  // Una vuelta al inicio no tiene salidas: siempre va al inicio.
  if (node.kind === 'goto') return [];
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
  if (node.kind === 'goto') return node;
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
  if (node.kind === 'goto') {
    // Solo los campos de este paso: un borrador de la IA puede traer, por ejemplo, opciones.
    return { kind: 'goto', mode: node.mode, message: typeof node.message === 'string' ? node.message : '', position };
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

export const newAiNode = (position: FlowNode['position'], connectionId = ''): FlowNode => ({
  kind: 'ai',
  connectionId,
  message: '',
  instructions: '',
  knowledge: '',
  options: [],
  onError: null,
  position,
});

export const newGotoNode = (position: FlowNode['position'], mode: 'start' | 'restart' = 'start'): FlowNode => ({
  kind: 'goto',
  mode,
  message: '',
  position,
});

/** Lo que hace una vuelta al inicio, en pocas palabras. */
export const gotoLabel = (mode: string) => (mode === 'restart' ? 'Start over' : 'Back to start');

/**
 * Salidas que vuelven atrás: las que llevan al inicio o a un paso por el que ya pasó el camino
 * desde el inicio (recorriendo en profundidad, en el orden de las salidas). Un paso al que se
 * llega por dos caminos no cuenta como vuelta. El lienzo las marca en lugar de tirar una línea larga.
 * Devuelve las claves `paso:salida`.
 */
export function backExits(definition: FlowDefinition): Set<string> {
  const back = new Set<string>();
  const { nodes, start } = definition;
  for (const [id, node] of Object.entries(nodes)) {
    for (const port of flowPorts(node)) if (port.next === start && nodes[start]) back.add(`${id}:${port.id}`);
  }
  if (!nodes[start]) return back;
  const done = new Set<string>();
  const onPath = new Set<string>([start]);
  const stack = [{ id: start, ports: flowPorts(nodes[start]), next: 0 }];
  while (stack.length > 0) {
    const top = stack[stack.length - 1];
    if (top.next >= top.ports.length) {
      stack.pop();
      onPath.delete(top.id);
      done.add(top.id);
      continue;
    }
    const port = top.ports[top.next++];
    const target = port.next;
    if (!target || !nodes[target]) continue;
    if (onPath.has(target)) back.add(`${top.id}:${port.id}`);
    else if (!done.has(target)) {
      onPath.add(target);
      stack.push({ id: target, ports: flowPorts(nodes[target]), next: 0 });
    }
  }
  return back;
}

/** Un paso del flujo tal como se resume en la vista previa de la IA. */
export interface FlowPreviewStep {
  id: string;
  kind: 'message' | 'ai' | 'api' | 'goto';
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
    if (node.kind === 'goto') {
      const what = node.mode === 'restart' ? 'Start over, clearing saved answers' : 'Back to start, keeping saved answers';
      return { id, kind: 'goto', text: node.message.trim() || what, exits: [`${what} → ${definition.start}`], handoff: false };
    }
    return { id, kind: node.kind === 'ai' ? 'ai' : 'message', text: node.message, exits, handoff: node.kind !== 'ai' && !!node.handoff };
  });
}

/**
 * Pone posición a los pasos que no tienen: la del mismo paso en `previous`, si existe, o una
 * columna por distancia al inicio, como el servicio de flujos con los borradores de la IA.
 */
export function placeNodes(definition: FlowDefinition, previous?: FlowDefinition | null): FlowDefinition {
  const nodes = { ...definition.nodes };
  const column = new Map<string, number>();
  const queue: string[] = [];
  if (nodes[definition.start]) {
    column.set(definition.start, 0);
    queue.push(definition.start);
  }
  for (let i = 0; i < queue.length; i++) {
    const id = queue[i];
    for (const port of flowPorts(nodes[id])) {
      if (port.next && nodes[port.next] && !column.has(port.next)) {
        column.set(port.next, column.get(id)! + 1);
        queue.push(port.next);
      }
    }
  }
  const last = Math.max(0, ...column.values());
  for (const id of Object.keys(nodes).sort()) {
    if (!column.has(id)) {
      column.set(id, last + 1);
      queue.push(id);
    }
  }
  const taken = new Set<string>();
  const has = (node: FlowNode) => node.position && Number.isFinite(node.position.x) && Number.isFinite(node.position.y);
  for (const [id, node] of Object.entries(nodes)) {
    const before = previous?.nodes[id];
    if (!has(node) && before && has(before)) nodes[id] = { ...node, position: before.position };
    if (has(nodes[id])) taken.add(`${nodes[id].position.x},${nodes[id].position.y}`);
  }
  const rows = new Map<number, number>();
  for (const id of queue) {
    if (has(nodes[id])) continue;
    const c = column.get(id)!;
    let row = rows.get(c) ?? 0;
    while (taken.has(`${c * 340},${row * 200}`)) row++;
    taken.add(`${c * 340},${row * 200}`);
    nodes[id] = { ...nodes[id], position: { x: c * 340, y: row * 200 } };
    rows.set(c, row + 1);
  }
  return { ...definition, nodes };
}
