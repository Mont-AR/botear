// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { openApp } from '../testing/app';

vi.mock('../lib/config', () => ({ REAL_API: true }));

const conversation = (id: string) => ({
  id, botId: 'b1', contactName: `Contacto ${id}`, contact: id, currentNode: null, variables: {},
  handledBy: 'agent', assignedTo: null, lastInboundAt: 1,
});
const message = (id: string, conversationId = 'c1') => ({
  id, conversationId, direction: 'in', author: { kind: 'contact' }, body: `Mensaje ${id}`,
  status: null, error: null, createdAt: Number(id),
});

let app: Awaited<ReturnType<typeof openApp>>;
let messages: ReturnType<typeof message>[];
let thread: HTMLElement;

const scrollTo = (top: number) => {
  thread.scrollTop = top;
  thread.dispatchEvent(new Event('scroll'));
};
const refresh = async () => {
  await app.store.refresh();
  app.text();
  await new Promise((resolve) => setTimeout(resolve));
};

beforeEach(async () => {
  messages = [message('1'), message('2'), message('3', 'c2')];
  app = await openApp('bots/b1/conversations/c1', {
    '/bots': { bots: [{ id: 'b1', name: 'Bot', service: 'telegram', flowId: 'f1', status: 'active', connection: {} }] },
    '/conversations': () => ({ conversations: [conversation('c1'), conversation('c2')], messages }),
    'POST /conversations/c1/messages': () => {
      messages = [...messages, message('9')];
      return {};
    },
  });
  await app.see('Mensaje 1');
  thread = document.querySelector<HTMLElement>('[data-testid=thread]')!;
  // happy-dom no calcula medidas.
  Object.defineProperties(thread, { scrollHeight: { value: 1000 }, clientHeight: { value: 200 } });
  await refresh();
});
afterEach(() => app.close());

it('no mueve a quien lee mensajes anteriores, ni al refrescar ni si llega uno nuevo', async () => {
  scrollTo(100);
  await refresh();
  expect(thread.scrollTop).toBe(100);
  messages = [...messages, message('4')];
  await refresh();
  expect(app.text()).toContain('Mensaje 4');
  expect(thread.scrollTop).toBe(100);
});

it('sigue los mensajes nuevos si está al final', async () => {
  scrollTo(790);
  messages = [...messages, message('4')];
  await refresh();
  expect(thread.scrollTop).toBeGreaterThan(790);
});

it('baja al final al abrir otra conversación y al responder', async () => {
  scrollTo(100);
  app.go('bots/b1/conversations/c2');
  await app.see('Mensaje 3');
  await vi.waitFor(() => expect(thread.scrollTop).toBeGreaterThan(100));

  app.go('bots/b1/conversations/c1');
  await app.see('Mensaje 1');
  await refresh();
  scrollTo(100);
  app.fill('input[aria-label=Reply]', 'Hola');
  app.text();
  document.querySelector('.composer form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
  await app.see('Mensaje 9');
  await vi.waitFor(() => expect(thread.scrollTop).toBeGreaterThan(100));
});
