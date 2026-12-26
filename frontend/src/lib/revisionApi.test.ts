import { expect, it, vi } from 'vitest';
import { realApi } from './realApi';

// Caso de la revisión adversaria de todo el proyecto: dos personas agregan un endpoint a la vez.
it('agregar dos endpoints a la vez conserva los dos', async () => {
  let saved: Array<{ path: string }> = [];
  vi.stubGlobal('fetch', async (_url: string, init?: RequestInit) => {
    const body = JSON.stringify({ id: 'c', name: 'C', baseUrl: 'https://api.example.com', endpoints: saved, connections: [{ id: 'c', endpoints: saved }] });
    await new Promise((resolve) => setTimeout(resolve, 5));
    if (init?.method === 'PUT') saved = JSON.parse(String(init.body)).endpoints;
    return new Response(body, { headers: { 'Content-Type': 'application/json' } });
  });
  const add = (path: string) => realApi.saveApiEndpoint('c', null, { method: 'GET', path, description: '', responseExample: '' } as never);
  await Promise.all([add('/uno'), add('/dos')]);
  expect(saved.map((endpoint) => endpoint.path).sort()).toEqual(['/dos', '/uno']);
});

it('si otra persona cambió los endpoints, vuelve a leer y conserva los suyos', async () => {
  let saved = [{ method: 'GET', path: '/viejo' }];
  let version = 1;
  vi.stubGlobal('fetch', async (_url: string, init?: RequestInit) => {
    if (init?.method !== 'PUT') {
      const answer = Response.json({ connections: [{ id: 'c', endpoints: saved, endpointsVersion: String(version) }] });
      if (version === 1) {
        saved = [...saved, { method: 'GET', path: '/ajeno' }];
        version = 2;
      }
      return answer;
    }
    const body = JSON.parse(String(init.body));
    if (body.version !== String(version)) return Response.json({ error: { code: 'conflict', message: 'Changed' } }, { status: 409 });
    saved = body.endpoints;
    return Response.json({});
  });
  await realApi.saveApiEndpoint('c', null, { method: 'GET', path: '/mio', description: '', responseExample: '' } as never);
  expect(saved.map((endpoint) => endpoint.path)).toEqual(['/viejo', '/ajeno', '/mio']);
});
