// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Failure, openApp, type Answers } from '../testing/app';

vi.mock('../lib/config', () => ({ REAL_API: true }));

// Casos de la revisión adversaria de todo el proyecto.

const conversation = (id: string, contactName: string) => ({
  id, botId: 'b1', contactName, contact: id, currentNode: null, variables: {}, handledBy: 'agent', assignedTo: null, lastInboundAt: Date.now(),
});
const base: Answers = {
  '/bots': { bots: [{ id: 'b1', name: 'Bot', service: 'telegram', flowId: 'f1', status: 'active', connection: { status: 'connected', values: {}, secretsSet: [] } }] },
  '/conversations': { conversations: [conversation('c1', 'Ana'), conversation('c2', 'Beto')], messages: [] },
  'POST /conversations/c1/messages': {},
  'POST /conversations/c2/messages': {},
};
const field = () => document.querySelector<HTMLInputElement>('input[aria-label=Reply]')!;
const send = () => field().closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
const posts = () => app.calls.filter((call) => call.startsWith('POST'));

let app: Awaited<ReturnType<typeof openApp>>;
let broken: boolean;

beforeEach(() => {
  broken = false;
});
afterEach(() => app.close());

async function write(text: string) {
  app = await openApp('bots/b1/conversations/c1', { ...base, '/roles': () => (broken ? new Failure(503, 'unavailable') : { roles: [] }) });
  await app.see('Ana');
  await vi.waitFor(() => expect(field()).not.toBeNull());
  app.fill('input[aria-label=Reply]', text);
  app.text();
}

it('lo escrito para un contacto no pasa a la conversación de otro', async () => {
  await write('Tu resultado, Ana: 123');
  app.go('bots/b1/conversations/c2');
  await vi.waitFor(() => expect(field().placeholder).toBe('Reply to Beto'));
  expect(field().value).toBe('');
});

it('enviar dos veces seguidas manda un solo mensaje', async () => {
  await write('Hola');
  send();
  send();
  await vi.waitFor(() => expect(field().value).toBe(''));
  expect(posts()).toHaveLength(1);
});

it('si el mensaje salió y falla el refresco, no dice que falló', async () => {
  await write('Hola');
  broken = true;
  send();
  await vi.waitFor(() => expect(posts()).toHaveLength(1));
  await new Promise((resolve) => setTimeout(resolve, 100));
  app.text();
  expect(field().value).toBe('');
});

it('salir del editor con cambios sin guardar avisa o los conserva', async () => {
  const flow = { id: 'f1', name: 'Uno', description: '', isExample: false, updatedAt: 1, definition: { schemaVersion: 1, start: 's', nodes: { s: { message: 'hola', options: [], position: { x: 0, y: 0 } } } } };
  const ask = vi.fn(() => false);
  vi.stubGlobal('confirm', ask);
  app = await openApp('flows/f1', { ...base, '/flows': { flows: [flow], options: [], examples: [] } });
  await app.see('Saved');
  app.fill('input.title', 'Cambio largo');
  await app.see('Unsaved');
  app.go('bots');
  app.text();
  const warned = ask.mock.calls.length > 0 || /unsaved/i.test(app.text());
  app.go('flows/f1');
  app.text();
  expect(warned || document.querySelector<HTMLInputElement>('input.title')!.value === 'Cambio largo').toBe(true);
});
