// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Failure, openApp } from './testing/app';

vi.mock('./lib/config', () => ({ REAL_API: true }));

let app: Awaited<ReturnType<typeof openApp>>;
afterEach(async () => {
  vi.useRealTimers();
  await app.close();
});

describe('la edición local', () => {
  it('muestra una pantalla propia en cada ruta y avisa en las que no existen', async () => {
    app = await openApp('flows');
    await app.see('Your flows');
    for (const [route, expected] of [
      ['organization', 'Business name'],
      ['organization/settings', 'Business name'],
      ['organization/mcp', 'MCP access'],
      ['organization/ai', 'AI connections'],
      ['organization/team', "We couldn't find this page"],
      ['organization/roles', "We couldn't find this page"],
      ['invite/abc', "We couldn't find this page"],
      ['nada/%E0%A4%A', "We couldn't find this page"],
      ['bots/otro', "We couldn't find this bot"],
    ]) {
      app.go(route);
      await app.see(expected);
    }
  });

  it('deja hacer todo a la única persona, sin mostrar un equipo', async () => {
    app = await openApp('flows');
    await app.see('Your flows');
    expect(app.store.isOwner).toBe(true);
    expect(app.store.hasTeam).toBe(false);
    for (const permission of ['flows.delete', 'bots.delete', 'conversations.delete'] as const) expect(app.store.can(permission)).toBe(true);
    expect(app.text()).not.toContain('Roles and permissions');
  });

  it('pide entrar sin sesión y avisa si el servidor no responde', async () => {
    app = await openApp('flows', { '/me': new Failure(401, 'unauthorized') });
    await app.see('Sign in to continue.');
    await app.close();
    app = await openApp('flows', { '/setup': new Failure(502, 'unavailable') });
    await app.see("Botear isn't responding");
  });

  it('sale y vuelve a pedir la entrada', async () => {
    app = await openApp('flows', { 'POST /logout': {} });
    await app.see('Your flows');
    await app.store.signOut();
    await app.see('Sign in to continue.');
    expect(app.calls).toContain('POST /logout');
  });

  it('no repite el alta si la cuenta se creó pero falló la primera carga', async () => {
    let created = false;
    let down = true;
    app = await openApp('flows', {
      'GET /setup': () => ({ needsSetup: !created, mode: 'local' }),
      'POST /setup': () => {
        created = true;
        return {};
      },
      '/flows': () => (down ? new Failure(502, 'unavailable') : { flows: [], options: [], examples: [] }),
    });
    await app.see('Create your account');
    app.fill('input[type=password]', 'una-clave-larga');
    app.submit();
    await app.see("Botear isn't responding");
    down = false;
    document.querySelector<HTMLButtonElement>('button')!.click();
    await app.see('Your flows');
    expect(app.calls.filter((call) => call === 'POST /setup')).toHaveLength(1);
  });

  it('vuelve a pedir la entrada si la sesión vence con las conversaciones abiertas', async () => {
    let expired = false;
    const bot = { id: 'b1', name: 'Sales', flowId: 'f1', service: 'telegram', status: 'active', connection: { status: 'connected', values: {}, secretsSet: [] } };
    app = await openApp('flows', {
      '/me': () =>
        expired
          ? new Failure(401, 'unauthorized')
          : { user: { id: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner' }, organization: { name: 'La Espiga', timeZone: 'UTC' } },
      '/bots': { bots: [bot] },
    });
    await app.see('Your flows');
    vi.useFakeTimers();
    app.go('bots/b1/conversations');
    expect(app.text()).toContain('Conversations');
    expired = true;
    await vi.advanceTimersByTimeAsync(4500);
    expect(app.text()).toContain('Sign in to continue.');
  });
});
