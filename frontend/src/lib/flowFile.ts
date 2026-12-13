// Archivo para exportar e importar flujos. Es JSON y se lee igual en la demo, en Botear local y
// en la nube. Las conexiones se guardan solo por nombre y tipo: nunca su URL ni su clave.
import { ApiError } from './errors';
import { normalizeDefinition } from './flow';
import type { FlowDefinition } from './types';

export const FLOW_FILE_FORMAT = 'botear-flow';
export const FLOW_FILE_VERSION = 1;
const MAX_FILE_BYTES = 1 << 20;

type ConnectionKind = 'api' | 'ai';

export interface FlowFile {
  format: typeof FLOW_FILE_FORMAT;
  version: number;
  name: string;
  description: string;
  definition: FlowDefinition;
  /** Las conexiones que usa el flujo, por su id en la instalación de origen. */
  connections: Record<string, { kind: ConnectionKind; name: string }>;
}

/** Lo que se manda a importar: el servidor crea un flujo nuevo con esto. */
export interface FlowImport {
  name: string;
  description: string;
  definition: FlowDefinition;
}

interface NamedConnection {
  id: string;
  name: string;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

const connectionKind = (node: unknown): ConnectionKind | null => {
  if (!isRecord(node)) return null;
  return node.kind === 'api' || node.kind === 'ai' ? node.kind : null;
};

/** Arma el archivo de un flujo. */
export function exportFlow(
  flow: { name: string; description: string; definition: FlowDefinition },
  connections: { api: NamedConnection[]; ai: NamedConnection[] },
): string {
  const used: FlowFile['connections'] = {};
  for (const node of Object.values(flow.definition.nodes)) {
    const kind = connectionKind(node);
    if (!kind || !('connectionId' in node) || !node.connectionId) continue;
    const found = connections[kind].find((item) => item.id === node.connectionId);
    if (found) used[node.connectionId] = { kind, name: found.name };
  }
  const file: FlowFile = {
    format: FLOW_FILE_FORMAT,
    version: FLOW_FILE_VERSION,
    name: flow.name,
    description: flow.description,
    definition: flow.definition,
    connections: used,
  };
  return JSON.stringify(file, null, 2) + '\n';
}

/** Nombre de archivo para descargar, sin caracteres raros. */
export function flowFileName(name: string): string {
  const base = name
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 60);
  return `${base || 'flow'}.botear-flow.json`;
}

/**
 * Lee un archivo exportado. También acepta un flujo tal como lo devuelve la API, o solo su
 * definición. El formato completo lo valida el servidor al importar.
 */
export function parseFlowFile(text: string): FlowFile {
  if (new TextEncoder().encode(text).length > MAX_FILE_BYTES) throw new ApiError('invalid', 'The file is larger than 1 MB.');
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    throw new ApiError('invalid', 'The file must be a JSON flow exported from Botear.');
  }
  if (!isRecord(data)) throw new ApiError('invalid', "This file doesn't have a Botear flow.");
  if (data.format === FLOW_FILE_FORMAT && typeof data.version === 'number' && data.version > FLOW_FILE_VERSION) {
    throw new ApiError('invalid', 'This file comes from a newer Botear. Update Botear to import it.');
  }
  const definition = isRecord(data.definition) ? data.definition : data;
  if (typeof definition.start !== 'string' || !isRecord(definition.nodes)) {
    throw new ApiError('invalid', "This file doesn't have a Botear flow.");
  }
  const connections: FlowFile['connections'] = {};
  if (isRecord(data.connections)) {
    for (const [id, value] of Object.entries(data.connections)) {
      if (isRecord(value) && (value.kind === 'api' || value.kind === 'ai') && typeof value.name === 'string') {
        connections[id] = { kind: value.kind, name: value.name };
      }
    }
  }
  const name = typeof data.name === 'string' && data.name.trim() ? data.name.trim() : 'Imported flow';
  return {
    format: FLOW_FILE_FORMAT,
    version: FLOW_FILE_VERSION,
    name: name.slice(0, 100),
    description: typeof data.description === 'string' ? data.description.trim().slice(0, 500) : '',
    definition: normalizeDefinition(definition as unknown as FlowDefinition),
    connections,
  };
}

/**
 * Asocia cada paso de API o de IA con una conexión de esta instalación del mismo tipo y con el
 * mismo nombre. Si no la hay, el paso queda sin conexión para elegirla en el editor.
 */
export function matchConnections(
  file: FlowFile,
  connections: { api: NamedConnection[]; ai: NamedConnection[] },
): { flow: FlowImport; missing: number } {
  const definition = structuredClone(file.definition);
  let missing = 0;
  const sameName = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();
  for (const node of Object.values(definition.nodes as Record<string, unknown>)) {
    const kind = connectionKind(node);
    if (!kind || !isRecord(node)) continue;
    const original = typeof node.connectionId === 'string' ? node.connectionId : '';
    const named = original ? file.connections[original] : undefined;
    const local =
      (named && named.kind === kind ? connections[kind].find((item) => sameName(item.name, named.name)) : undefined) ??
      // Sin nombre en el archivo, sirve si es la misma instalación.
      (!named ? connections[kind].find((item) => item.id === original) : undefined);
    node.connectionId = local?.id ?? '';
    if (!local) missing++;
  }
  return { flow: { name: file.name, description: file.description, definition }, missing };
}

/** Descarga un texto como archivo desde el navegador. */
export function downloadText(fileName: string, text: string): void {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
