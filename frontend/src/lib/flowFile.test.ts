import { describe, expect, it } from 'vitest';
import { exportFlow, flowFileName, matchConnections, parseFlowFile } from './flowFile';
import type { FlowDefinition } from './types';

const definition = {
  start: 'a',
  nodes: {
    a: { message: 'Hola', options: [{ label: 'Stock', next: 'b' }], position: { x: 0, y: 0 } },
    b: { kind: 'api', connectionId: 'api_1', method: 'GET', path: '/stock', position: { x: 1, y: 0 } },
    c: { kind: 'ai', connectionId: 'ai_1', message: 'Hola', options: [], position: { x: 2, y: 0 } },
  },
} as unknown as FlowDefinition;

const here = { api: [{ id: 'api_1', name: 'Stock' }], ai: [{ id: 'ai_1', name: 'Claude' }] };

describe('archivo de flujo', () => {
  it('exporta con el nombre y el tipo de cada conexión, sin URLs ni claves', () => {
    const text = exportFlow({ name: 'Ventas', description: 'Mostrador', definition }, here);
    const file = JSON.parse(text);
    expect(file).toMatchObject({ format: 'botear-flow', version: 1, name: 'Ventas', description: 'Mostrador' });
    expect(file.connections).toEqual({ api_1: { kind: 'api', name: 'Stock' }, ai_1: { kind: 'ai', name: 'Claude' } });
    expect(text).not.toContain('baseUrl');
  });

  it('al importar en otra instalación, busca las conexiones por tipo y nombre', () => {
    const file = parseFlowFile(exportFlow({ name: 'Ventas', description: '', definition }, here));
    const other = { api: [{ id: 'api_9', name: ' stock ' }], ai: [{ id: 'ai_9', name: 'Otra' }] };
    const { flow, missing } = matchConnections(file, other);
    const nodes = flow.definition.nodes as Record<string, { connectionId?: string }>;
    expect(nodes.b.connectionId).toBe('api_9');
    expect(nodes.c.connectionId).toBe('');
    expect(missing).toBe(1);
    // El archivo original no cambia.
    expect((file.definition.nodes as Record<string, { connectionId?: string }>).b.connectionId).toBe('api_1');
  });

  it('acepta un flujo de la API o solo la definición', () => {
    expect(parseFlowFile(JSON.stringify({ id: 'f1', name: 'Uno', description: 'D', definition })).name).toBe('Uno');
    const bare = parseFlowFile(JSON.stringify(definition));
    expect(bare.name).toBe('Imported flow');
    expect(matchConnections(bare, here).missing).toBe(0);
  });

  it('completa los campos opcionales de un paso de API que no los trae', () => {
    const start = { message: 'Hola', options: [{ label: 'Ver', next: 'buscar' }], position: { x: 0, y: 0 } };
    const buscar = { kind: 'api', connectionId: '', method: 'GET', path: '/items', position: { x: 0, y: 0 } };
    const file = parseFlowFile(JSON.stringify({ start: 'inicio', nodes: { inicio: start, buscar } }));
    expect(file.definition.nodes.buscar).toMatchObject({ body: '', itemTemplate: '', onEmpty: null });
  });

  it('rechaza lo que no es un flujo', () => {
    expect(() => parseFlowFile('nope')).toThrow('JSON');
    expect(() => parseFlowFile('[1]')).toThrow("doesn't have a Botear flow");
    expect(() => parseFlowFile('{"start":"a"}')).toThrow("doesn't have a Botear flow");
    expect(() => parseFlowFile(JSON.stringify({ format: 'botear-flow', version: 2, definition }))).toThrow('newer Botear');
  });

  it('arma un nombre de archivo legible', () => {
    expect(flowFileName('Atención al cliente!')).toBe('atencion-al-cliente.botear-flow.json');
    expect(flowFileName('***')).toBe('flow.botear-flow.json');
  });
});
