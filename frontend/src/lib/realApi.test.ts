import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './errors';
import { auth, realApi } from './realApi';
import { OWNER_ROLE } from './types';

type Call = { url: string; init: RequestInit };

function mockFetch(routes: Record<string, { status?: number; body?: unknown }>) {
  const calls: Call[] = [];
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    calls.push({ url, init });
    const route = routes[`${init.method} ${url}`];
    if (!route) return new Response(JSON.stringify({ error: { code: 'not_found', message: 'Not found.' } }), { status: 404 });
    if (route.status === 204) return new Response(null, { status: 204 });
    return new Response(JSON.stringify(route.body ?? {}), { status: route.status ?? 200 });
  });
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe('realApi', () => {
  it('arma el snapshot con los servicios', async () => {
    mockFetch({
      'GET /api/me': { body: { user: { id: 'u1', name: 'Ana', email: 'a@b.c', role: 'owner' }, organization: { name: 'Org', timeZone: 'UTC' } } },
      'GET /api/members': {
        body: {
          members: [
            { id: 'u1', name: 'Ana', email: 'a@b.c', role: 'owner' },
            { id: 'u2', name: 'Bruno', email: 'b@b.c', role: null },
          ],
        },
      },
      'GET /api/roles': { body: { roles: [{ id: 'r1', name: 'Agent', description: '', permissions: ['bots.view'], conversationDefault: [], conversationOverrides: {} }] } },
      'GET /api/flows': { body: { flows: [{ id: 'f1', name: 'Uno' }], options: [{ id: 'f1', name: 'Uno' }], examples: [{ id: 'ex', name: 'Ej' }] } },
      'GET /api/bots': { body: { bots: [] } },
      'GET /api/api-connections': { body: { connections: [{ id: 'api_1', name: 'Stock', baseUrl: 'https://x', authHeader: '', secretSet: false, endpoints: [] }] } },
      'GET /api/ai-connections': { body: { connections: [{ id: 'ai_1', name: 'Asistente', provider: 'anthropic', model: 'claude-opus-5-5', baseUrl: 'https://api.anthropic.com', secretSet: true }] } },
      'GET /api/conversations': {
        body: {
          conversations: [],
          messages: [{ id: 'm1', conversationId: 'c1', direction: 'out', author: { kind: 'human', userId: 'u1' }, body: 'hola', status: 'delivered', error: null, createdAt: 1 }],
        },
      },
    });
    const snapshot = await realApi.snapshot();
    expect(snapshot.user.role).toBe(OWNER_ROLE);
    expect(snapshot.flowOptions).toEqual([{ id: 'f1', name: 'Uno' }]);
    expect(snapshot.examples).toHaveLength(1);
    expect(snapshot.messages[0].author).toEqual({ kind: 'human', userId: 'u1', name: 'Ana' });
    expect(snapshot.roles.map((role) => role.id)).toEqual(['r1']);
    expect(snapshot.members[1].role).toBeNull();
    expect(snapshot.apiConnections.map((item) => item.id)).toEqual(['api_1']);
    expect(snapshot.aiConnections.map((item) => item.id)).toEqual(['ai_1']);
  });

  it('pasa el código de falta confirmar el correo y el de demasiados intentos', async () => {
    mockFetch({ 'POST /api/login': { status: 403, body: { error: { code: 'unverified', message: 'Confirm your email first.' } } } });
    await expect(auth.login('a@b.co', 'x')).rejects.toMatchObject({ code: 'unverified', message: 'Confirm your email first.' });
    mockFetch({ 'POST /api/login': { status: 429, body: { error: { code: 'rate_limited', message: 'Wait.' } } } });
    await expect(auth.login('a@b.co', 'x')).rejects.toMatchObject({ code: 'rate_limited' });
  });

  it('asigna conversaciones con /conversations/{id}/assignee', async () => {
    const calls = mockFetch({ 'PUT /api/conversations/c1/assignee': { body: {} } });
    await realApi.assignConversation('c1', 'u2');
    await realApi.assignConversation('c1', null);
    expect(calls.map((call) => JSON.parse(call.init.body as string))).toEqual([{ assignee: 'u2' }, { assignee: null }]);
  });

  it('detecta endpoints con el documento que busca el servidor, ajustando las rutas', async () => {
    const document = JSON.stringify({ openapi: '3.0.0', paths: { '/api/v2/pokemon': { get: { responses: {} } } } });
    const calls = mockFetch({
      'GET /api/api-connections': {
        body: { connections: [{ id: 'api_1', name: 'Poke', baseUrl: 'https://x.example/api/v2', authHeader: '', secretSet: false, endpoints: [] }] },
      },
      'POST /api/api-connections/api_1/openapi': { body: { url: 'https://x.example/openapi.json', document } },
      'PUT /api/api-connections/api_1/endpoints': { body: {} },
    });
    const result = await realApi.detectApiEndpoints('api_1', { url: '' });
    expect(result).toEqual({ detected: 1, skipped: 0, url: 'https://x.example/openapi.json' });
    expect(JSON.parse(calls[1].init.body as string)).toEqual({ url: '' });
    expect(JSON.parse(calls[2].init.body as string).endpoints[0]).toMatchObject({ method: 'GET', path: '/pokemon', source: 'detected' });
  });

  it('importa un flujo con POST /flows/import', async () => {
    const definition = { start: 'a', nodes: {} };
    const calls = mockFetch({ 'POST /api/flows/import': { status: 201, body: { flow: { id: 'f9', name: 'X' }, clearedConnections: 0 } } });
    const result = await realApi.importFlow({ name: 'X', description: '', definition });
    expect(result.flow.id).toBe('f9');
    expect(JSON.parse(calls[0].init.body as string)).toEqual({ name: 'X', description: '', definition });
  });

  it('guarda los endpoints como lista completa, sin ids nuevos', async () => {
    const existing = { id: 'ep_1', method: 'GET', path: '/a', description: '', source: 'manual', response: null };
    const calls = mockFetch({
      'GET /api/api-connections': {
        body: { connections: [{ id: 'api_1', name: 'Stock', baseUrl: 'https://x', authHeader: '', secretSet: false, endpoints: [existing] }] },
      },
      'PUT /api/api-connections/api_1/endpoints': { body: {} },
    });
    await realApi.saveApiEndpoint('api_1', null, { method: 'GET', path: '/b', description: ' Lista ', responseExample: '{"items":[{"id":1}]}' });
    const sent = JSON.parse(calls[1].init.body as string);
    expect(sent.endpoints).toHaveLength(2);
    expect(sent.endpoints[0]).toEqual(existing);
    expect(sent.endpoints[1]).toMatchObject({ id: '', method: 'GET', path: '/b', description: 'Lista', source: 'manual' });
    expect(sent.endpoints[1].response).not.toBeNull();
    await expect(
      realApi.saveApiEndpoint('api_1', null, { method: 'GET', path: '/a', description: '', responseExample: '' }),
    ).rejects.toMatchObject({ code: 'conflict' });
  });

  it('crea y cambia conexiones', async () => {
    const calls = mockFetch({
      'POST /api/api-connections': { status: 201, body: { id: 'api_1' } },
      'PUT /api/api-connections/api_1': { body: { id: 'api_1' } },
      'DELETE /api/api-connections/api_1': { status: 204 },
    });
    const input = { name: 'Stock', baseUrl: 'https://x', authHeader: 'Authorization', secret: 'k' };
    await realApi.saveApiConnection(null, input);
    await realApi.saveApiConnection('api_1', input);
    await realApi.deleteApiConnection('api_1');
    expect(calls.map((call) => `${call.init.method} ${call.url}`)).toEqual([
      'POST /api/api-connections',
      'PUT /api/api-connections/api_1',
      'DELETE /api/api-connections/api_1',
    ]);
  });

  it('crea, prueba y borra conexiones a la IA', async () => {
    const calls = mockFetch({
      'POST /api/ai-connections': { status: 201, body: { id: 'ai_1' } },
      'PUT /api/ai-connections/ai_1': { body: { id: 'ai_1' } },
      'POST /api/ai-connections/ai_1/test': { body: { reply: 'Hola' } },
      'POST /api/ai-connections/test': { status: 424, body: { error: { code: 'upstream', message: 'limit: 0' } } },
      'DELETE /api/ai-connections/ai_1': { status: 204 },
    });
    const input = { name: 'Asistente', provider: 'openai' as const, model: 'm', baseUrl: '', secret: 'k' };
    await realApi.saveAiConnection(null, input);
    await realApi.saveAiConnection('ai_1', input);
    expect(await realApi.testAiConnection('ai_1')).toEqual({ reply: 'Hola' });
    await expect(realApi.testAiDraft(null, input)).rejects.toMatchObject({ code: 'upstream', message: 'limit: 0' });
    await realApi.deleteAiConnection('ai_1');
    expect(calls.map((call) => `${call.init.method} ${call.url}`)).toEqual([
      'POST /api/ai-connections',
      'PUT /api/ai-connections/ai_1',
      'POST /api/ai-connections/ai_1/test',
      'POST /api/ai-connections/test',
      'DELETE /api/ai-connections/ai_1',
    ]);
  });

  it('pide a la IA un borrador de flujo con la charla y el borrador actual', async () => {
    const result = { reply: 'Listo', name: 'Pizzería', definition: null, issues: [] };
    const calls = mockFetch({ 'POST /api/flows/assistant': { body: result } });
    const messages = [{ role: 'user' as const, content: 'Una pizzería' }];
    expect(await realApi.flowAssistant('ai_1', messages, null)).toEqual(result);
    expect(JSON.parse(String(calls[0].init.body))).toEqual({ connectionId: 'ai_1', messages, definition: null });
  });

  it('manda el encabezado del cliente y convierte los errores', async () => {
    const calls = mockFetch({
      'PUT /api/flows/f%2F1': { status: 400, body: { error: { code: 'invalid', message: 'This flow has 1 issue to fix.' } } },
      'POST /api/login': { status: 401, body: { error: { code: 'unauthorized', message: 'Wrong email or password.' } } },
    });
    await expect(realApi.saveFlow('f/1', { name: 'x', definition: { start: 'a', nodes: {} } })).rejects.toMatchObject({
      code: 'invalid',
      message: 'This flow has 1 issue to fix.',
    });
    expect((calls[0].init.headers as Record<string, string>)['X-Botear-Client']).toBe('web');
    await expect(auth.login('a@b.c', 'x')).rejects.toBeInstanceOf(ApiError);
  });

  it('lo que todavía no existe falla con un mensaje claro', async () => {
    await expect(realApi.syncTemplates('b1')).rejects.toMatchObject({ code: 'invalid' });
  });

  it('sin conexión dice que Botear no responde', async () => {
    vi.stubGlobal('fetch', async () => {
      throw new TypeError('network');
    });
    await expect(realApi.snapshot()).rejects.toMatchObject({ code: 'unavailable' });
  });
});
