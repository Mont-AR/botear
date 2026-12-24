// Cambios a la lista de endpoints de una conexión. Se calculan en el navegador con las mismas
// reglas en la demo y en una instalación: el servidor guarda la lista y vuelve a validarla.
import { detectOpenApi, inferResponse, validateEndpointPath, type OpenApiPlace } from './apiSchema';
import { ApiError } from './errors';
import type { ApiEndpoint } from './types';

/** De dónde sale el documento: una URL que busca el servidor, o el documento pegado. */
export type OpenApiSource = { url: string } | { document: string };

export interface DetectResult {
  detected: number;
  skipped: number;
  /** Dónde se encontró el documento, si se buscó por URL. */
  url: string | null;
}

export interface EndpointInput {
  method: ApiEndpoint['method'];
  path: string;
  description: string;
  responseExample: string;
  /** La IA que lo agrega, si no es la persona. */
  addedBy?: string;
}

/** De un ejemplo de respuesta se guarda solo la forma. Editar uno detectado lo vuelve propio del usuario. */
export function withEndpoint(
  endpoints: ApiEndpoint[],
  endpointId: string | null,
  input: EndpointInput,
  newId: () => string,
): ApiEndpoint[] {
  const path = input.path.trim();
  const pathIssue = validateEndpointPath(path);
  if (pathIssue) throw new ApiError('invalid', pathIssue);
  if (input.method !== 'GET' && input.method !== 'POST') throw new ApiError('invalid', 'Flows can only call GET and POST endpoints.');
  if (endpoints.some((item) => item.id !== endpointId && item.method === input.method && item.path === path)) {
    throw new ApiError('conflict', 'This connection already has that endpoint.');
  }
  let response: ApiEndpoint['response'];
  try {
    response = inferResponse(input.responseExample);
  } catch {
    throw new ApiError('invalid', 'The example response must be valid JSON.');
  }
  const values = { method: input.method, path, description: input.description.trim(), source: 'manual' as const, addedBy: input.addedBy, response };
  if (!endpointId) return [...endpoints, { id: newId(), ...values }];
  if (!endpoints.some((item) => item.id === endpointId)) throw new ApiError('not_found', "Couldn't find the endpoint.");
  return endpoints.map((item) => (item.id === endpointId ? { ...item, ...values } : item));
}

export function withoutEndpoint(endpoints: ApiEndpoint[], endpointId: string): ApiEndpoint[] {
  if (!endpoints.some((item) => item.id === endpointId)) throw new ApiError('not_found', "Couldn't find the endpoint.");
  return endpoints.filter((item) => item.id !== endpointId);
}

/** El documento manda sobre lo detectado antes; lo que cargó el usuario no se toca. */
export function withDetectedEndpoints(
  endpoints: ApiEndpoint[],
  document: string,
  newId: () => string,
  place: OpenApiPlace = {},
  addedBy?: string,
): { endpoints: ApiEndpoint[]; detected: number; skipped: number } {
  let result: ReturnType<typeof detectOpenApi>;
  try {
    result = detectOpenApi(document, place);
  } catch (error) {
    throw new ApiError('invalid', (error as Error).message);
  }
  const manual = endpoints.filter((item) => item.source === 'manual');
  const detected = result.endpoints
    .filter((item) => !manual.some((own) => own.method === item.method && own.path === item.path))
    .map((item): ApiEndpoint => ({ id: newId(), source: 'detected', addedBy, ...item }));
  return { endpoints: [...detected, ...manual], detected: detected.length, skipped: result.skipped };
}
