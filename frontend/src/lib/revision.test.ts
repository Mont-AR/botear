import { expect, it } from 'vitest';
import { runTool } from './assistant/tools';
import { validateFlow } from './mock/engine';

// Casos de la revisión adversaria de todo el proyecto.

it('el asistente lee entero un flujo largo, o se entera de que está cortado', async () => {
  const nodes = {
    s: { kind: 'ai', connectionId: 'a', message: 'Hola', instructions: 'x', knowledge: 'k'.repeat(19900), options: [], onError: 'fin', position: { x: 0, y: 0 } },
    fin: { message: 'PASO FINAL', options: [], position: { x: 0, y: 0 } },
  };
  const data = { flows: [{ id: 'f', name: 'F', description: '', updatedAt: 1, isExample: false, definition: { schemaVersion: 1, start: 's', nodes } }], examples: [], bots: [] };
  const result = await runTool('get_flow', { flowId: 'f' }, { data: () => data, refresh: async () => undefined, approve: async () => true } as never);
  expect(result.isError || result.content.includes('PASO FINAL')).toBe(true);
});

it('validar una cadena larga de APIs no congela el editor', () => {
  const nodes: Record<string, unknown> = { m: { message: 'x', options: [{ label: 'a', next: 'a0' }] }, fin: { message: 'f', options: [] } };
  for (let i = 0; i < 14; i += 1) {
    const next = i === 13 ? 'fin' : `a${i + 1}`;
    nodes[`a${i}`] = { kind: 'api', connectionId: 'c', method: 'GET', path: '/', body: '', saveAs: 'r', listPath: '.', itemTemplate: 'x', maxItems: 1, sampleResponse: '', onSuccess: next, onEmpty: next, onError: next };
  }
  const started = performance.now();
  validateFlow({ schemaVersion: 1, start: 'm', nodes } as never);
  expect(performance.now() - started).toBeLessThan(300);
});
