// Reglas de la sección 7 de PROYECTO.md. Viven aquí solo para la demo: en el
// producto real, este motor corre en `flows`, nunca en el navegador.
import { flowPorts, normalizeDefinition } from '../flow';
import type {
  AiNode,
  ApiNode,
  ApiTestMode,
  FlowDefinition,
  FlowIssue,
  FlowNode,
  FlowOption,
  MessageNode,
  SimulationResult,
  SimulationState,
} from '../types';

export const MAX_MESSAGE_LENGTH = 4000;
/** Llamadas seguidas por cada mensaje del contacto, para que un flujo no consulte sin fin. */
export const MAX_API_CHAIN = 5;
const MAX_ANSWER_LENGTH = 500;
export const MAX_INSTRUCTIONS_LENGTH = 4000;
export const MAX_KNOWLEDGE_LENGTH = 20000;
/** En la demo no hay modelo: el paso de IA contesta siempre esto. */
export const DEMO_AI_REPLY = "(The AI answers here. The demo doesn't call any AI: install Botear and connect one to try it.)";

type Variables = Record<string, unknown>;

const NAME = /^[a-zA-Z][a-zA-Z0-9_]*$/;
const PLACEHOLDER = /\{\{\s*([\w.]+)\s*\}\}/g;

/** Solo propiedades propias: una plantilla no puede leer `constructor` ni `__proto__`. */
function lookup(source: unknown, path: string): unknown {
  let value = source;
  for (const key of path.split('.')) {
    if (value === null || typeof value !== 'object' || !Object.hasOwn(value, key)) return undefined;
    value = (value as Record<string, unknown>)[key];
  }
  return value;
}

/** Una sola pasada: un dato de la API o del contacto que traiga `{{...}}` no se vuelve a expandir. */
export function fillTemplate(text: string, variables: unknown, encode: (value: string) => string = (value) => value): string {
  return text.replace(PLACEHOLDER, (_, path: string) => {
    const value = lookup(variables, path);
    return typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean' ? encode(String(value)) : '';
  });
}

export function renderNode(node: Pick<MessageNode, 'message' | 'options'>, variables?: Variables): string {
  const message = variables ? fillTemplate(node.message, variables) : node.message;
  if (node.options.length === 0) return message;
  const list = node.options.map((option, i) => `${i + 1}. ${option.label}`).join('\n');
  return `${message}\n\n${list}`;
}

const limit = (text: string) => (text.length > MAX_MESSAGE_LENGTH ? `${text.slice(0, MAX_MESSAGE_LENGTH - 1)}…` : text);

function parseJson(text: string): { ok: boolean; value?: unknown } {
  try {
    return { ok: true, value: JSON.parse(text) };
  } catch {
    return { ok: false };
  }
}

const placeholders = (text: string) => [...text.matchAll(PLACEHOLDER)].map((match) => match[1].split('.')[0]);

/** Relativa a la conexión y sin salir de ella, tampoco con los puntos o las barras codificados. */
function validPath(path: string): boolean {
  if (!path.startsWith('/') || path.startsWith('//') || /[\s\\#]/.test(path)) return false;
  try {
    return !decodeURIComponent(path.split('?')[0]).split(/[/\\]/).includes('..');
  } catch {
    return false;
  }
}

function validateApiNode(id: string, node: ApiNode, issues: FlowIssue[]): void {
  const add = (message: string) => issues.push({ nodeId: id, message });
  if (!node.connectionId) add('Choose an API connection.');
  // La ruta no puede salir del servidor de la conexión.
  if (!validPath(node.path)) {
    add('The path must start with / and stay on the connection’s server.');
  }
  if (node.method !== 'GET' && node.method !== 'POST') add('Choose the method: GET or POST.');
  if (!NAME.test(node.saveAs)) add('The response variable needs a name with letters, numbers, or underscores.');
  if (node.method === 'POST' && node.body.trim() && !parseJson(node.body).ok) {
    add('The body must be valid JSON. Put variables inside quotes.');
  }
  if (node.listPath && !node.itemTemplate.trim()) add('Describe how to show each item of the list.');
  if (node.sampleResponse.trim() && !parseJson(node.sampleResponse).ok) add('The sample response must be valid JSON.');
}

/** Largo de la cadena más larga de llamadas seguidas desde un paso. `Infinity` si forman un ciclo.
 *  `known` guarda lo ya calculado, para mirar cada paso una sola vez; mientras se calcula vale `Infinity`. */
function apiChain(definition: FlowDefinition, id: string, known: Map<string, number>): number {
  const node = definition.nodes[id];
  if (node?.kind !== 'api') return 0;
  const found = known.get(id);
  if (found !== undefined) return found;
  known.set(id, Infinity);
  const length = 1 + Math.max(0, ...flowPorts(node).map((port) => (port.next ? apiChain(definition, port.next, known) : 0)));
  known.set(id, length);
  return length;
}

export function validateFlow(raw: FlowDefinition): FlowIssue[] {
  const definition = normalizeDefinition(raw);
  const issues: FlowIssue[] = [];
  const start = definition.nodes[definition.start];

  if (!start) {
    return [{ nodeId: null, message: 'The flow needs a start message.' }];
  }
  if (start.kind === 'api' || start.kind === 'goto') {
    issues.push({ nodeId: definition.start, message: 'The flow has to start with a message.' });
  } else if (start.kind !== 'ai' && start.options.length === 0) {
    issues.push({ nodeId: definition.start, message: 'The start message needs at least one option.' });
  }

  const reachable = new Set<string>();
  const pending = [definition.start];
  while (pending.length > 0) {
    const id = pending.pop()!;
    if (reachable.has(id) || !definition.nodes[id]) continue;
    reachable.add(id);
    for (const port of flowPorts(definition.nodes[id])) {
      if (port.next) pending.push(port.next);
    }
  }

  const saved = new Set(Object.values(definition.nodes).flatMap((node) => (node.saveAs ? [node.saveAs] : [])));

  const chains = new Map<string, number>();
  for (const [id, node] of Object.entries(definition.nodes)) {
    if (node.kind === 'api') {
      validateApiNode(id, node, issues);
      for (const port of flowPorts(node)) {
        if (!port.next || !definition.nodes[port.next]) {
          issues.push({ nodeId: id, message: `“${port.label}” has no next step.` });
        }
      }
      if (apiChain(definition, id, chains) > MAX_API_CHAIN) {
        issues.push({ nodeId: id, message: `Send a message at least every ${MAX_API_CHAIN} API calls.` });
      }
    } else if (node.kind === 'goto') {
      if (node.mode !== 'start' && node.mode !== 'restart') {
        issues.push({ nodeId: id, message: 'Choose whether to keep the saved answers.' });
      }
      if (node.message.length > MAX_MESSAGE_LENGTH) {
        issues.push({ nodeId: id, message: `The message is over ${MAX_MESSAGE_LENGTH} characters.` });
      }
    } else if (node.kind === 'ai') {
      const add = (message: string) => issues.push({ nodeId: id, message });
      if (!node.connectionId) add('Choose an AI connection.');
      if (!node.message.trim()) add('Write the message that starts the conversation with the AI.');
      if (node.instructions.length > MAX_INSTRUCTIONS_LENGTH) add(`The instructions are over ${MAX_INSTRUCTIONS_LENGTH} characters.`);
      if (node.knowledge.length > MAX_KNOWLEDGE_LENGTH) add(`The information is over ${MAX_KNOWLEDGE_LENGTH} characters.`);
      if (renderNode(node).length > MAX_MESSAGE_LENGTH) add(`The message is over ${MAX_MESSAGE_LENGTH} characters.`);
      node.options.forEach((option, i) => {
        if (!option.label.trim()) add(`Option ${i + 1} has no text.`);
        if (!option.next || !definition.nodes[option.next]) add(`Option ${i + 1} has no connected reply.`);
      });
      if (!node.onError || !definition.nodes[node.onError]) add('“Failed” has no next step.');
    } else {
      if (!node.message.trim()) {
        issues.push({ nodeId: id, message: 'This message is empty.' });
      }
      if (renderNode(node).length > MAX_MESSAGE_LENGTH) {
        issues.push({ nodeId: id, message: `The message is over ${MAX_MESSAGE_LENGTH} characters.` });
      }
      if (node.saveAs && !NAME.test(node.saveAs)) {
        issues.push({ nodeId: id, message: 'The variable needs a name with letters, numbers, or underscores.' });
      }
      if (node.freeText) {
        if (!node.saveAs) issues.push({ nodeId: id, message: 'Choose a variable to save the answer.' });
        if (!node.freeText.next || !definition.nodes[node.freeText.next]) {
          issues.push({ nodeId: id, message: 'The answer has no next step.' });
        }
      }
      node.options.forEach((option, i) => {
        if (!option.label.trim()) {
          issues.push({ nodeId: id, message: `Option ${i + 1} has no text.` });
        }
        if (!option.next || !definition.nodes[option.next]) {
          issues.push({ nodeId: id, message: `Option ${i + 1} has no connected reply.` });
        }
      });
    }

    const texts = node.kind === 'api' ? [node.path, node.body] : [node.message];
    for (const name of new Set(texts.flatMap(placeholders))) {
      if (!saved.has(name)) issues.push({ nodeId: id, message: `No step saves the variable “${name}”.` });
    }
    if (!reachable.has(id)) {
      issues.push({ nodeId: id, message: "This step can't be reached from the start." });
    }
  }
  return issues;
}

/** Arma la ruta real: cada valor se codifica para que no pueda cambiarla. */
export const buildPath = (path: string, variables: Variables) => fillTemplate(path, variables, encodeURIComponent);

/** Cada valor se escapa para que no pueda cambiar la estructura del JSON. */
export const buildBody = (body: string, variables: Variables) =>
  fillTemplate(body, variables, (value) => JSON.stringify(value).slice(1, -1));

/** Convierte la respuesta en variables y elige la salida. En la demo, la respuesta es la de ejemplo. */
export function applyApiResponse(
  node: ApiNode,
  response: unknown,
): { next: string | null; value: Record<string, unknown> | null } {
  const base = response !== null && typeof response === 'object' && !Array.isArray(response) ? response : {};
  if (!node.listPath) return { next: node.onSuccess, value: { ...base } };

  const list = node.listPath === '.' ? response : lookup(response, node.listPath);
  // Una respuesta con otra forma es un fallo de la integración, no una búsqueda sin resultados.
  if (!Array.isArray(list)) return { next: node.onError, value: null };
  const items = list.slice(0, Math.min(Math.max(node.maxItems, 1), 10));
  const value = {
    ...base,
    count: list.length,
    list: items.map((item) => fillTemplate(node.itemTemplate, item)).join('\n\n'),
  };
  return { next: list.length > 0 ? node.onSuccess : node.onEmpty, value };
}

function matchOption(node: Pick<MessageNode, 'options'>, input: string): FlowOption | null {
  // Primero por su texto, que es lo que manda un botón, y después por su número en la lista.
  const text = input.trim().toLowerCase();
  const byLabel = node.options.find((option) => option.label.trim().toLowerCase() === text);
  if (byLabel) return byLabel;
  return /^\d+$/.test(text) ? (node.options[Number(text) - 1] ?? null) : null;
}

/** Avanza un paso. Se usa igual en el chat integrado y en el bot. */
export function stepFlow(
  raw: FlowDefinition,
  state: SimulationState,
  input: string,
  apiMode: ApiTestMode = 'sample',
): SimulationResult {
  const definition = normalizeDefinition(raw);
  const answer = (nodeId: string, startVariables: Variables): SimulationResult => {
    let variables = { ...startVariables };
    const trace: string[] = [];
    // Mensajes de una vuelta al inicio, que van antes del mensaje del inicio.
    const replies: string[] = [];
    let id = nodeId;
    let node: FlowNode | undefined = definition.nodes[id];

    for (let calls = 0, jumps = 0; node?.kind === 'api' || node?.kind === 'goto'; ) {
      if (node.kind === 'goto') {
        // En un flujo guardado el inicio es un mensaje: una segunda vuelta sería un ciclo.
        if (++jumps > 1) {
          node = undefined;
          break;
        }
        const text = fillTemplate(node.message, variables).trim();
        if (text) replies.push(limit(text));
        if (node.mode === 'restart') {
          variables = {};
          trace.push('↺ Start over: saved answers cleared');
        } else {
          trace.push('↩ Back to start');
        }
        id = definition.start;
        node = definition.nodes[id];
        continue;
      }
      // Un flujo guardado no llega a este tope: protege a uno que cambió con conversaciones abiertas.
      if (calls >= MAX_API_CHAIN) {
        node = undefined;
        break;
      }
      calls++;
      let next: string | null;
      const request = `${node.method} ${buildPath(node.path, variables)}`;
      if (apiMode === 'error') {
        next = node.onError;
        trace.push(`${request} → simulated failure`);
      } else {
        // Sin resultados: la misma ruta de la lista, pero vacía.
        const response =
          apiMode === 'sample'
            ? parseJson(node.sampleResponse || '{}').value
            : node.listPath === '.' || !node.listPath
              ? []
              : node.listPath.split('.').reduceRight<unknown>((inner, key) => ({ [key]: inner }), []);
        const result = applyApiResponse(node, response);
        next = result.next;
        if (result.value) variables[node.saveAs] = result.value;
        trace.push(`${request} → ${apiMode === 'empty' ? 'simulated empty response' : node.sampleResponse ? 'sample response' : 'no sample response'}`);
      }
      id = next && definition.nodes[next] ? next : definition.start;
      node = definition.nodes[id];
    }

    if (!node) {
      return { state: { nodeId: null, variables: {} }, replies, options: [], handoff: false, trace };
    }
    return {
      state: { nodeId: id, variables },
      replies: [...replies, limit(renderNode(node, variables))],
      options: node.options.map((option) => option.label),
      handoff: node.kind !== 'ai' && !!node.handoff,
      trace,
    };
  };

  const variables = state.variables ?? {};
  const current = state.nodeId ? definition.nodes[state.nodeId] : null;
  // Sin conversación, nodo eliminado o nodo final: se vuelve a iniciar. Una conversación no se
  // detiene en una llamada a una API ni en una vuelta al inicio; si quedó ahí, el flujo cambió.
  if (!state.nodeId || !current || current.kind === 'api' || current.kind === 'goto' || (current.kind !== 'ai' && current.options.length === 0 && !current.freeText)) {
    return answer(definition.start, {});
  }

  if (current.kind === 'ai') return stepAi(definition, state.nodeId, current, variables, input, apiMode, answer);

  if (current.freeText) {
    const text = input.trim().slice(0, MAX_ANSWER_LENGTH);
    const next = current.freeText.next;
    if (!text || !next || !definition.nodes[next]) return answer(state.nodeId, variables);
    return answer(next, current.saveAs ? { ...variables, [current.saveAs]: text } : variables);
  }

  const option = matchOption(current, input);
  if (option?.next && definition.nodes[option.next]) {
    const saved = current.saveAs ? { ...variables, [current.saveAs]: option.value?.trim() || option.label } : variables;
    return answer(option.next, saved);
  }
  // Respuesta no reconocida: se repite el nodo actual.
  return answer(state.nodeId, variables);
}

/** Paso de IA en la demo: las salidas se eligen igual que en el motor, pero el modelo no existe. */
function stepAi(
  definition: FlowDefinition,
  id: string,
  node: AiNode,
  variables: Variables,
  input: string,
  apiMode: ApiTestMode,
  answer: (nodeId: string, variables: Variables) => SimulationResult,
): SimulationResult {
  const option = matchOption(node, input);
  if (option?.next && definition.nodes[option.next]) return answer(option.next, variables);
  if (!input.trim()) return answer(id, variables);
  if (apiMode === 'error') {
    const result = answer(node.onError && definition.nodes[node.onError] ? node.onError : definition.start, variables);
    return { ...result, trace: ['AI → simulated failure', ...result.trace] };
  }
  return {
    state: { nodeId: id, variables },
    replies: [DEMO_AI_REPLY],
    options: node.options.map((item) => item.label),
    handoff: false,
    trace: ['AI → sample answer'],
  };
}
