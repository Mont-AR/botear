// @vitest-environment happy-dom
import { flushSync, mount, unmount } from 'svelte';
import { expect, it, vi } from 'vitest';
import ChatTester from './ChatTester.svelte';

const pending: Array<(value: unknown) => void> = [];
const simulate = vi.hoisted(() => vi.fn());
vi.mock('../api', () => ({ api: { simulate } }));

// Caso de la revisión adversaria de todo el proyecto.
it('no manda otro mensaje de prueba mientras espera la respuesta', async () => {
  const answer = { state: { nodeId: 's' }, options: [], replies: ['hola'], trace: [], handoff: false };
  simulate.mockResolvedValueOnce(answer).mockImplementation(() => new Promise((resolve) => pending.push(resolve)));
  const definition = { schemaVersion: 1, start: 's', nodes: { s: { message: 'hola', options: [], position: { x: 0, y: 0 } } } };
  const view = mount(ChatTester, { target: document.body, props: { definition, blocked: false, onactive: () => undefined } as never });
  await vi.waitFor(() => expect(document.body.textContent).toContain('hola'));
  const field = document.querySelector<HTMLInputElement>('input[aria-label="Test message"]')!;
  for (const text of ['uno', 'dos']) {
    field.value = text;
    field.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    field.closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  expect(simulate).toHaveBeenCalledTimes(2);
  await unmount(view);
});
