import { vi } from 'vitest';

/** Lo que contesta el servidor falso, por `MÉTODO ruta` o por ruta. Una función puede cambiar en cada pedido. */
export type Answers = Record<string, unknown | (() => unknown)>;

export class Failure {
  constructor(
    public status: number,
    public code: string,
    public message = code,
  ) {}
}

export const owner = { id: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner' };

const defaults: Answers = {
  '/setup': { needsSetup: false, mode: 'local' },
  '/me': { user: owner, organization: { name: 'La Espiga', timeZone: 'UTC' } },
  '/members': { members: [owner] },
  '/roles': { roles: [] },
  '/flows': { flows: [], options: [], examples: [] },
  '/bots': { bots: [] },
  '/conversations': { conversations: [], messages: [] },
  '/api-connections': { connections: [] },
  '/ai-connections': { connections: [] },
  '/me/tokens': { tokens: [] },
  '/me/apps': { apps: [], available: true },
};

/** Abre la app de verdad contra un servidor falso, en la ruta dada. La prueba tiene que simular `config` con `REAL_API: true`. */
export async function openApp(route: string, answers: Answers = {}) {
  const all: Answers = { ...defaults, ...answers };
  const calls: string[] = [];
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    const path = new URL(url, 'http://botear.test').pathname.replace(/^\/api/, '');
    const key = `${init?.method ?? 'GET'} ${path}`;
    calls.push(key);
    const found = all[key] ?? all[path] ?? new Failure(404, 'not_found', `Not found: ${path}`);
    const answer = typeof found === 'function' ? found() : found;
    return answer instanceof Failure
      ? Response.json({ error: { code: answer.code, message: answer.message } }, { status: answer.status })
      : Response.json(answer);
  });
  location.hash = `#/${route}`;
  // Módulos nuevos en cada prueba: el store y la sesión empiezan de cero, con su propia copia de Svelte.
  vi.resetModules();
  const { flushSync, mount, unmount } = await import('svelte');
  const { default: App } = await import('../App.svelte');
  const { store } = await import('../lib/store.svelte');
  const app = mount(App, { target: document.body });
  const text = () => {
    flushSync();
    return document.body.textContent ?? '';
  };
  return {
    store,
    calls,
    text,
    /** Espera a que se vea ese texto. */
    see: (expected: string) => vi.waitFor(() => { if (!text().includes(expected)) throw new Error(`No se ve "${expected}": ${text().slice(0, 400)}`); }),
    go: (path: string) => {
      location.hash = `#/${path}`;
      window.dispatchEvent(new Event('hashchange'));
      flushSync();
    },
    fill: (selector: string, value: string) => {
      const input = document.querySelector<HTMLInputElement>(selector)!;
      input.value = value;
      input.dispatchEvent(new Event('input', { bubbles: true }));
    },
    submit: () => document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })),
    close: async () => {
      await unmount(app);
      document.body.innerHTML = '';
      vi.unstubAllGlobals();
    },
  };
}
