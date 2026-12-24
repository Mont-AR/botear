// Tipos de lo que devuelve un endpoint: se deducen de un ejemplo o de un documento OpenAPI.
import type { ApiEndpoint, ApiSchema } from './types';

const MAX_DEPTH = 8;
const MAX_FIELDS = 100;
const MAX_ARRAY_SAMPLE = 20;
const MAX_DOCUMENT_BYTES = 1_000_000;
const MAX_ENDPOINTS = 500;
/** Un documento puede repetir referencias hasta crecer sin límite. */
const MAX_SCHEMA_NODES = 5_000;

const UNKNOWN: ApiSchema = { type: 'unknown' };

/** Une dos formas de una misma lista: `null` cede ante el otro tipo y lo incompatible queda sin definir. */
function mergeSchemas(a: ApiSchema, b: ApiSchema): ApiSchema {
  if (a.type === 'null') return b;
  if (b.type === 'null') return a;
  if (a.type === 'object' && b.type === 'object') {
    const fields = a.fields.map(({ name, schema }) => {
      const other = b.fields.find((field) => field.name === name);
      return { name, schema: other ? mergeSchemas(schema, other.schema) : schema };
    });
    for (const field of b.fields) {
      if (fields.length < MAX_FIELDS && !fields.some((item) => item.name === field.name)) fields.push(field);
    }
    return { type: 'object', fields };
  }
  if (a.type === 'array' && b.type === 'array') return { type: 'array', items: mergeSchemas(a.items, b.items) };
  return a.type === b.type ? a : UNKNOWN;
}

export function inferSchema(value: unknown, depth = 0): ApiSchema {
  if (value === null) return { type: 'null' };
  if (depth >= MAX_DEPTH) return UNKNOWN;
  if (Array.isArray(value)) {
    const items = value.slice(0, MAX_ARRAY_SAMPLE).map((item) => inferSchema(item, depth + 1));
    return { type: 'array', items: items.length > 0 ? items.reduce(mergeSchemas) : UNKNOWN };
  }
  if (typeof value === 'object') {
    const fields = Object.entries(value as object)
      .slice(0, MAX_FIELDS)
      .map(([name, item]) => ({ name, schema: inferSchema(item, depth + 1) }));
    return { type: 'object', fields };
  }
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') return { type: typeof value } as ApiSchema;
  return UNKNOWN;
}

/** Vacío es que no se sabe qué devuelve. Lanza un error si no es JSON. */
export function inferResponse(example: string): ApiSchema | null {
  return example.trim() ? inferSchema(JSON.parse(example)) : null;
}

/** Texto corto para la tabla, por ejemplo `array of objects`. */
export function schemaSummary(schema: ApiSchema | null): string {
  if (!schema) return 'Not specified';
  if (schema.type === 'unknown') return 'any';
  if (schema.type !== 'array') return schema.type;
  const items = schemaSummary(schema.items);
  if (schema.items.type === 'unknown') return 'array';
  if (schema.items.type === 'array') return `array of ${items}`;
  return `array of ${items === 'null' ? 'null' : `${items}s`}`;
}

/** Los campos en orden, con su nivel, para mostrarlos como árbol. Vacío si no tiene campos. */
export function schemaFields(schema: ApiSchema | null, depth = 0): { name: string; type: string; depth: number }[] {
  if (!schema) return [];
  if (schema.type === 'array') return schemaFields(schema.items, depth);
  if (schema.type !== 'object') return [];
  return schema.fields.flatMap(({ name, schema: field }) => [
    { name, type: schemaSummary(field), depth },
    ...schemaFields(field, depth + 1),
  ]);
}

/** Un ejemplo con esa forma, para poder editarla. Nunca tiene datos reales porque no se guardan. */
export function schemaExample(schema: ApiSchema | null): string {
  return schema ? JSON.stringify(exampleOf(schema), null, 2) : '';
}

function exampleOf(schema: ApiSchema): unknown {
  switch (schema.type) {
    case 'string':
      return 'text';
    case 'number':
      return 0;
    case 'boolean':
      return true;
    case 'array':
      return schema.items.type === 'unknown' ? [] : [exampleOf(schema.items)];
    case 'object':
      return Object.fromEntries(schema.fields.map(({ name, schema: field }) => [name, exampleOf(field)]));
    default:
      return null;
  }
}

/** Relativa a la URL de la conexión, igual que en un paso de un flujo. */
export function validateEndpointPath(path: string): string | null {
  if (!path.startsWith('/')) return 'The path must start with /.';
  if (path.startsWith('//') || /[\s\\#]/.test(path) || path.split(/[/?]/).includes('..')) {
    return 'Use a path under the connection URL, without spaces or "..".';
  }
  return null;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

/** Solo referencias internas, y recorriendo propiedades propias. */
function resolveRef(document: Record<string, unknown>, ref: unknown): unknown {
  if (typeof ref !== 'string' || !ref.startsWith('#/')) return undefined;
  let current: unknown = document;
  for (const raw of ref.slice(2).split('/')) {
    const key = raw.replace(/~1/g, '/').replace(/~0/g, '~');
    if (!isRecord(current) || !Object.hasOwn(current, key)) return undefined;
    current = current[key];
  }
  return current;
}

function readSchema(document: Record<string, unknown>, raw: unknown, seen: string[], depth: number, budget: { nodes: number }): ApiSchema {
  if (!isRecord(raw) || depth >= MAX_DEPTH || --budget.nodes < 0) return UNKNOWN;
  if (raw.$ref !== undefined) {
    // Un esquema que se referencia a sí mismo no termina nunca.
    if (typeof raw.$ref !== 'string' || seen.includes(raw.$ref)) return UNKNOWN;
    return readSchema(document, resolveRef(document, raw.$ref), [...seen, raw.$ref], depth, budget);
  }
  if (Array.isArray(raw.allOf) && raw.allOf.length > 0) {
    return raw.allOf.map((part) => readSchema(document, part, seen, depth, budget)).reduce(mergeSchemas);
  }
  // OpenAPI 3.1 permite `["string", "null"]`.
  const type = Array.isArray(raw.type) ? raw.type.find((item) => item !== 'null') : raw.type;
  if (type === 'array' || raw.items !== undefined) {
    return { type: 'array', items: readSchema(document, raw.items, seen, depth + 1, budget) };
  }
  if (type === 'object' || isRecord(raw.properties)) {
    const properties = isRecord(raw.properties) ? Object.entries(raw.properties).slice(0, MAX_FIELDS) : [];
    return {
      type: 'object',
      fields: properties.map(([name, schema]) => ({ name, schema: readSchema(document, schema, seen, depth + 1, budget) })),
    };
  }
  if (type === 'integer' || type === 'number') return { type: 'number' };
  if (type === 'string' || type === 'boolean' || type === 'null') return { type };
  return UNKNOWN;
}

/** La primera respuesta exitosa con JSON. OpenAPI 2 la guarda en `schema` y OpenAPI 3 en `content`. */
function readResponse(document: Record<string, unknown>, operation: Record<string, unknown>, budget: { nodes: number }): ApiSchema | null {
  if (!isRecord(operation.responses)) return null;
  const code = Object.keys(operation.responses).filter((item) => /^2(\d\d|XX)$/i.test(item)).sort()[0];
  if (!code) return null;
  let response = operation.responses[code];
  if (isRecord(response) && response.$ref !== undefined) response = resolveRef(document, response.$ref);
  if (!isRecord(response)) return null;
  if (response.schema !== undefined) return readSchema(document, response.schema, [], 0, budget);
  if (!isRecord(response.content)) return null;
  const media = Object.keys(response.content).find((item) => item.includes('json'));
  const content = media ? response.content[media] : undefined;
  return isRecord(content) && content.schema !== undefined ? readSchema(document, content.schema, [], 0, budget) : null;
}

const OTHER_METHODS = ['put', 'patch', 'delete'];

export type DetectedEndpoint = Pick<ApiEndpoint, 'method' | 'path' | 'description' | 'response'>;

/** Dónde está el documento y a qué URL base llama la conexión, para ajustar las rutas. */
export interface OpenApiPlace {
  baseUrl?: string;
  documentUrl?: string;
}

const trimSlash = (path: string) => path.replace(/\/+$/, '');

function parseUrl(raw: string, base?: string): URL | null {
  try {
    return base ? new URL(raw, base) : new URL(raw);
  } catch {
    return null;
  }
}

/**
 * Las rutas del documento son relativas a su servidor (`servers` en OpenAPI 3, `basePath` en
 * OpenAPI 2). Los pasos de API las suman a la URL base de la conexión, así que se pasan a rutas
 * relativas a esa URL. Devuelve una función que da la ruta ajustada.
 */
function pathAdjuster(document: Record<string, unknown>, place: OpenApiPlace): (path: string) => string {
  const base = place.baseUrl ? parseUrl(place.baseUrl) : null;
  if (!base) return (path) => path;
  const basePath = trimSlash(base.pathname);
  let serverPath: string | null = null;
  const servers = Array.isArray(document.servers) ? document.servers : [];
  const first = servers.find((item) => isRecord(item) && typeof item.url === 'string');
  if (isRecord(first) && typeof first.url === 'string' && !first.url.includes('{')) {
    const server = parseUrl(first.url, place.documentUrl ?? base.href);
    if (server && server.host === base.host) serverPath = trimSlash(server.pathname);
  } else if (typeof document.basePath === 'string' && document.basePath.startsWith('/')) {
    serverPath = trimSlash(document.basePath);
  }
  return (path) => {
    const full = (serverPath ?? '') + path;
    if (basePath && full.startsWith(basePath + '/')) return full.slice(basePath.length);
    if (serverPath !== null && (basePath === '' || serverPath === basePath)) return full.slice(basePath.length);
    return path;
  };
}

/** Lee un documento OpenAPI en JSON. Los flujos solo llaman GET y POST: el resto se cuenta aparte. */
export function detectOpenApi(text: string, place: OpenApiPlace = {}): { endpoints: DetectedEndpoint[]; skipped: number } {
  if (new TextEncoder().encode(text).length > MAX_DOCUMENT_BYTES) throw new Error('The document is larger than 1 MB.');
  let document: unknown;
  try {
    document = JSON.parse(text);
  } catch {
    throw new Error('The document must be valid JSON.');
  }
  if (!isRecord(document) || !(document.openapi || document.swagger) || !isRecord(document.paths)) {
    throw new Error("This doesn't look like an OpenAPI document.");
  }
  const root = document;
  const adjust = pathAdjuster(document, place);
  const budget = { nodes: MAX_SCHEMA_NODES };
  const endpoints: DetectedEndpoint[] = [];
  let skipped = 0;
  for (const [documentPath, item] of Object.entries(document.paths as Record<string, unknown>)) {
    const path = adjust(documentPath);
    if (!isRecord(item) || validateEndpointPath(path)) continue;
    skipped += OTHER_METHODS.filter((method) => isRecord(item[method])).length;
    for (const method of ['get', 'post'] as const) {
      const operation = item[method];
      if (!isRecord(operation) || endpoints.length >= MAX_ENDPOINTS) continue;
      const text = [operation.summary, operation.description, operation.operationId].find((value) => typeof value === 'string' && value.trim());
      endpoints.push({
        method: method === 'get' ? 'GET' : 'POST',
        path,
        description: typeof text === 'string' ? text.trim().slice(0, 200) : '',
        response: readResponse(root, operation, budget),
      });
    }
  }
  if (endpoints.length === 0 && skipped === 0) throw new Error("This document doesn't list any endpoints.");
  return { endpoints, skipped };
}
