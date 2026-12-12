import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './mock/backend';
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
      'GET /api/members': { body: { members: [{ id: 'u1', name: 'Ana', email: 'a@b.c', role: 'owner' }] } },
      'GET /api/flows': { body: { flows: [{ id: 'f1', name: 'Uno' }], examples: [{ id: 'ex', name: 'Ej' }] } },
      'GET /api/bots': { body: { bots: [] } },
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
    expect(snapshot.roles).toEqual([]);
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
    await expect(realApi.createRole({ name: 'x', description: '' })).rejects.toMatchObject({ code: 'invalid' });
  });

  it('sin conexión dice que Botear no responde', async () => {
    vi.stubGlobal('fetch', async () => {
      throw new TypeError('network');
    });
    await expect(realApi.snapshot()).rejects.toMatchObject({ code: 'unavailable' });
  });
});
