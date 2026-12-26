// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Failure, openApp } from '../testing/app';

vi.mock('../lib/config', () => ({ REAL_API: true }));

const TEST = 'POST /ai-connections/test';
const CREATE = 'POST /ai-connections';
const saved = {
  id: 'ai_1', name: 'Gemini', provider: 'gemini', model: 'gemini-x', baseUrl: 'https://generativelanguage.googleapis.com/v1beta/openai',
  secretSet: true, maxTokens: 0, thinking: '', effort: '',
};

let app: Awaited<ReturnType<typeof openApp>>;
let answer: unknown;
let connections: (typeof saved)[];

const count = (call: string) => app.calls.filter((item) => item === call).length;
const button = (label: string) => [...document.querySelectorAll<HTMLButtonElement>('button')].find((item) => item.textContent?.trim() === label);
const click = (label: string) => {
  app.text();
  button(label)!.click();
  app.text();
};
const write = (selector: string, value: string) => {
  app.fill(selector, value);
  app.text();
};

beforeEach(async () => {
  answer = { reply: 'Connection OK.' };
  connections = [];
  app = await openApp('organization/ai', {
    '/ai-connections': () => ({ connections }),
    '/ai-connections/models': new Failure(424, 'upstream', 'No models'),
    [TEST]: () => (typeof answer === 'function' ? answer() : answer),
    [CREATE]: () => {
      connections = [saved];
      return saved;
    },
    'PUT /ai-connections/ai_1': () => saved,
  });
  await app.see('Add connection');
});
afterEach(() => app.close());

const fillNew = () => {
  click('Add connection');
  write('input[placeholder="Sales assistant"]', 'Gemini');
  write('input[type=password]', 'k');
  write('#ai-model', 'gemini-x');
};

it('prueba y, si anda, guarda', async () => {
  fillNew();
  click('Test & save');
  await app.see('The model answered: Connection OK.');
  expect(app.calls.indexOf(TEST)).toBeLessThan(app.calls.indexOf(CREATE));
  expect(document.querySelector('dialog')).toBeNull();
});

it('si no pasa, muestra el motivo, no guarda y deja guardar igual', async () => {
  answer = new Failure(424, 'upstream', 'The provider is limiting requests: limit: 0');
  fillNew();
  click('Test & save');
  await app.see('limit: 0');
  expect(count(CREATE)).toBe(0);
  expect(button('Test & save')).toBeUndefined();

  // El nombre no cambia la prueba; el modelo sí.
  write('input[placeholder="Sales assistant"]', 'Otro');
  expect(button('Save anyway')).toBeDefined();
  write('#ai-model', 'gemini-y');
  expect(button('Save anyway')).toBeUndefined();
  expect(app.text()).not.toContain('limit: 0');

  click('Test & save');
  await app.see('limit: 0');
  click('Save anyway');
  await vi.waitFor(() => expect(count(CREATE)).toBe(1));
  expect(count(TEST)).toBe(2);
});

it('un dato mal cargado no ofrece guardar igual', async () => {
  answer = new Failure(400, 'invalid', 'The connection needs a name.');
  fillNew();
  click('Test & save');
  await app.see('The connection needs a name.');
  expect(button('Save anyway')).toBeUndefined();
  expect(button('Test & save')!.disabled).toBe(false);
});

it('si se cambia el formulario mientras se prueba, no guarda lo que no se probó', async () => {
  let release!: () => void;
  const waiting = new Promise<void>((resolve) => (release = resolve));
  const original = globalThis.fetch;
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (url.endsWith('/ai-connections/test')) await waiting;
    return original(url, init);
  });
  fillNew();
  click('Test & save');
  expect(button('Testing…')!.disabled).toBe(true);
  write('#ai-model', 'otro');
  release();
  await vi.waitFor(() => {
    app.text();
    expect(button('Test & save')).toBeDefined();
  });
  expect(count(CREATE)).toBe(0);
});
