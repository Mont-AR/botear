// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Failure, openApp, owner } from './testing/app';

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

  describe('una app pide conectarse al MCP', () => {
    const request =
      'authorize?response_type=code&client_id=cli_1&redirect_uri=http%3A%2F%2F127.0.0.1%3A19876%2Fcallback' +
      '&code_challenge=abc&code_challenge_method=S256&state=xyz&resource=http%3A%2F%2Flocalhost%3A8080%2Fmcp';
    const button = (label: string) => [...document.querySelectorAll('button')].find((item) => item.textContent === label)!;

    it('pide entrar con la cuenta, después aprobar y vuelve a la app', async () => {
      let signedIn = false;
      const assign = vi.spyOn(location, 'assign').mockImplementation(() => undefined);
      app = await openApp(request, {
        '/me': () => (signedIn ? { user: owner, organization: { name: 'La Espiga', timeZone: 'UTC' } } : new Failure(401, 'unauthorized')),
        'POST /login': () => {
          signedIn = true;
          return {};
        },
        'POST /oauth/check': { clientName: 'OpenCode', redirectHost: '127.0.0.1:19876' },
        'POST /oauth/approve': { redirectTo: 'http://127.0.0.1:19876/callback?code=c' },
      });
      await app.see('Sign in to continue.');
      expect(app.calls).not.toContain('POST /oauth/check');
      app.submit();
      await app.see('OpenCode wants to use Botear as you');
      expect(app.text()).toContain('127.0.0.1:19876');
      expect(app.text()).not.toContain('Organization');
      expect(app.calls).not.toContain('POST /oauth/approve');
      button('Approve').click();
      await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('http://127.0.0.1:19876/callback?code=c'));
      assign.mockRestore();
    });

    it('muestra por qué no se puede y no ofrece aprobar', async () => {
      app = await openApp(request, { 'POST /oauth/check': new Failure(400, 'invalid', "This app isn't registered") });
      await app.see("This app isn't registered");
      expect(button('Approve')).toBeUndefined();
      await app.close();
      app = await openApp('authorize');
      await app.see("This link isn't a complete connection request.");
    });
  });

  it('en MCP access explica cómo entrar con la cuenta, o con un token si no se puede', async () => {
    app = await openApp('organization/mcp');
    await app.see("there's no token to copy");
    expect(app.text()).toContain('claude mcp add --transport http botear');
    expect(app.text()).not.toContain('Authorization: Bearer');
    await app.close();
    app = await openApp('organization/mcp', { '/me/apps': { apps: [], available: false } });
    await app.see('Replace the marker with your token.');
    expect(app.text()).not.toContain('No connected apps');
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
