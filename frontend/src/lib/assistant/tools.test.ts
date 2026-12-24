import { beforeEach, describe, expect, it } from 'vitest';
import { api } from '../api';
import { placeNodes } from '../flow';
import { backend } from '../mock/backend';
import { addTeam } from '../mock/team.fixture';
import type { FlowDefinition, Snapshot } from '../types';
import { runTool, schemaFields, TOOLS, type ToolContext } from './tools';
import { wholeRounds } from './wire';

let snapshot: Snapshot;
let asked: string[];
let allow: boolean;

const ctx: ToolContext = {
  data: () => snapshot,
  refresh: async () => {
    snapshot = await api.snapshot();
  },
  approve: async (summary) => {
    asked.push(summary);
    return allow;
  },
};

const version = (flowId: string) => snapshot.flows.find((flow) => flow.id === flowId)!.updatedAt;

const draft = {
  start: 'hola',
  nodes: {
    hola: { message: 'Hola, ¿qué buscás?', options: [{ label: 'Tortas', next: 'tortas' }] },
    tortas: { message: 'Tenemos de chocolate y de limón.', options: [] },
  },
};

beforeEach(async () => {
  backend.reset();
  asked = [];
  allow = true;
  await ctx.refresh();
});

describe('herramientas del asistente', () => {
  it('cada herramienta tiene nombre válido y parámetros de objeto', () => {
    for (const tool of TOOLS) {
      expect(tool.name).toMatch(/^[a-z_]{1,64}$/);
      expect(tool.parameters).toMatchObject({ type: 'object' });
    }
    expect(TOOLS.map((tool) => tool.name)).not.toContain('delete_flow');
  });

  it('crea un flujo, le pone posiciones y muestra el enlace', async () => {
    const outcome = await runTool('create_flow', { name: 'Tortas', definition: draft }, ctx);
    expect(outcome.isError).toBeFalsy();
    const { flowId } = JSON.parse(outcome.content);
    const flow = snapshot.flows.find((item) => item.id === flowId)!;
    expect(flow.name).toBe('Tortas');
    expect(flow.definition.nodes.tortas.position).toEqual({ x: 340, y: 0 });
    expect(outcome.card).toEqual({ kind: 'link', label: 'Open “Tortas”', href: `#/flows/${flowId}` });
  });

  it('un borrador con problemas no se guarda y vuelve como error', async () => {
    const before = snapshot.flows.length;
    const broken = { start: 'hola', nodes: { hola: { message: 'Hola', options: [{ label: 'Ver', next: 'nada' }] } } };
    const outcome = await runTool('create_flow', { name: 'Roto', definition: broken }, ctx);
    expect(outcome.isError).toBe(true);
    expect(JSON.parse(outcome.content)).toMatchObject({ saved: false });
    await ctx.refresh();
    expect(snapshot.flows).toHaveLength(before);
  });

  it('pide el OK antes de cambiar un flujo que usa un bot activo', async () => {
    allow = false;
    const original = snapshot.flows.find((flow) => flow.id === 'f-bakery')!;
    const outcome = await runTool('update_flow', { flowId: 'f-bakery', version: original.updatedAt, definition: draft }, ctx);
    expect(asked).toHaveLength(1);
    expect(outcome).toMatchObject({ isError: true, note: 'Change not allowed' });
    await ctx.refresh();
    expect(snapshot.flows.find((flow) => flow.id === 'f-bakery')!.updatedAt).toBe(original.updatedAt);

    allow = true;
    expect((await runTool('update_flow', { flowId: 'f-bakery', version: original.updatedAt, definition: draft }, ctx)).isError).toBeFalsy();
    expect(Object.keys(snapshot.flows.find((flow) => flow.id === 'f-bakery')!.definition.nodes)).toEqual(['hola', 'tortas']);
  });

  it('si el flujo cambió mientras esperaba el OK, no lo pisa', async () => {
    const original = snapshot.flows.find((flow) => flow.id === 'f-bakery')!;
    const approve = ctx.approve;
    ctx.approve = async () => {
      await new Promise((resolve) => setTimeout(resolve, 5));
      await api.saveFlow('f-bakery', { name: 'Cambiado por la persona', definition: original.definition });
      return true;
    };
    try {
      const outcome = await runTool('update_flow', { flowId: 'f-bakery', version: original.updatedAt, definition: draft }, ctx);
      expect(outcome).toMatchObject({ isError: true, note: 'The flow changed meanwhile' });
    } finally {
      ctx.approve = approve;
    }
    expect(snapshot.flows.find((flow) => flow.id === 'f-bakery')!.name).toBe('Cambiado por la persona');
  });

  it('acepta pasos sin options y avisa si options no es una lista', async () => {
    const sinOpciones = { start: 'hola', nodes: { hola: { message: 'Hola', options: [{ label: 'Chau', next: 'fin' }] }, fin: { message: 'Chau' } } };
    expect((await runTool('create_flow', { name: 'Corto', definition: sinOpciones }, ctx)).isError).toBeFalsy();
    const mal = { start: 'hola', nodes: { hola: { message: 'Hola', options: 'ninguna' } } };
    const outcome = await runTool('create_flow', { name: 'Mal', definition: mal }, ctx);
    expect(outcome.isError).toBe(true);
    expect(outcome.content).toContain('"options" must be a list');
  });

  it('crea una vuelta al inicio y descarta las opciones que traiga', async () => {
    const vuelta = {
      start: 'hola',
      nodes: { hola: { message: 'Hola', options: [{ label: 'Otra vez', next: 'volver' }] }, volver: { kind: 'goto', mode: 'restart', options: 'ninguna' } },
    };
    const outcome = await runTool('create_flow', { name: 'Vuelta', definition: vuelta }, ctx);
    expect(outcome.isError).toBeFalsy();
    const created = snapshot.flows.find((flow) => flow.name === 'Vuelta')!;
    expect(created.definition.nodes.volver).toMatchObject({ kind: 'goto', mode: 'restart', message: '' });
    expect(created.definition.nodes.volver).not.toHaveProperty('options');
  });

  it('no guarda sobre una versión vieja del flujo', async () => {
    const outcome = await runTool('update_flow', { flowId: 'f-cakes', version: version('f-cakes') - 1, definition: draft }, ctx);
    expect(outcome).toMatchObject({ isError: true, note: 'Read the flow again' });
    expect((await runTool('update_flow', { flowId: 'f-cakes', definition: draft }, ctx)).isError).toBe(true);
    const read = JSON.parse((await runTool('get_flow', { flowId: 'f-cakes' }, ctx)).content);
    const saved = await runTool('update_flow', { flowId: 'f-cakes', version: read.version, definition: draft }, ctx);
    expect(JSON.parse(saved.content).version).toBe(version('f-cakes'));
  });

  it('si alguien guarda entre la lectura y el guardado, no lo pisa', async () => {
    const stale = snapshot;
    const before = version('f-cakes');
    // Otro guardado llega por fuera; el asistente sigue viendo la lectura vieja.
    const cakes = stale.flows.find((flow) => flow.id === 'f-cakes')!;
    await api.saveFlow('f-cakes', { name: 'Tortas de otro', definition: cakes.definition, version: before });
    const staleCtx: ToolContext = { ...ctx, data: () => stale, refresh: async () => undefined };
    const outcome = await runTool('update_flow', { flowId: 'f-cakes', version: before, definition: draft }, staleCtx);
    expect(outcome).toMatchObject({ isError: true, note: 'The flow changed meanwhile' });
    await ctx.refresh();
    expect(snapshot.flows.find((flow) => flow.id === 'f-cakes')!.name).toBe('Tortas de otro');
  });

  it('si el refresco falla después de guardar, el guardado igual cuenta', async () => {
    let calls = 0;
    const flaky: ToolContext = {
      ...ctx,
      refresh: async () => {
        calls += 1;
        // La primera lectura anda; la de después de guardar falla.
        if (calls > 1) throw new Error('sin red');
        await ctx.refresh();
      },
    };
    // f-cakes no tiene bots activos: sin pedido de OK, el único refresco después de leer es el de después de guardar.
    const outcome = await runTool('update_flow', { flowId: 'f-cakes', version: version('f-cakes'), definition: draft }, flaky);
    expect(outcome.isError).toBeFalsy();
    expect(JSON.parse(outcome.content).saved).toBe(true);
    // Crear no lee antes: el único refresco es el de después de guardar.
    const created = await runTool('create_flow', { name: 'Sin red', definition: draft }, { ...ctx, refresh: async () => Promise.reject(new Error('sin red')) });
    expect(created.isError).toBeFalsy();
    expect(JSON.parse(created.content).saved).toBe(true);
    const stored = (await api.snapshot()).flows.find((flow) => flow.id === JSON.parse(created.content).flowId);
    expect(Object.keys(stored!.definition.nodes)).toEqual(['hola', 'tortas']);
  });

  it('acepta options null y rechaza options que no son una lista de etiquetas de texto', async () => {
    const conNull = { start: 'hola', nodes: { hola: { message: 'Hola', options: [{ label: 'Chau', next: 'fin' }] }, fin: { message: 'Chau', options: null } } };
    expect((await runTool('create_flow', { name: 'Null', definition: conNull }, ctx)).isError).toBeFalsy();
    const etiqueta = { start: 'hola', nodes: { hola: { message: 'Hola', options: [{ label: 1, next: null }] } } };
    expect((await runTool('create_flow', { name: 'Etiqueta', definition: etiqueta }, ctx)).content).toContain('"options" must be a list');
  });

  it('cambia sin preguntar un flujo que no usa ningún bot activo', async () => {
    const outcome = await runTool('update_flow', { flowId: 'f-cakes', version: version('f-cakes'), name: 'Tortas nuevas', definition: draft }, ctx);
    expect(outcome.isError).toBeFalsy();
    expect(asked).toHaveLength(0);
  });

  it('los ejemplos no se cambian', async () => {
    const outcome = await runTool('update_flow', { flowId: 'ex-salon', version: 0, definition: draft }, ctx);
    expect(outcome.isError).toBe(true);
    expect(outcome.content).toContain('read-only');
  });

  it('conecta una API sin clave y deja el campo para que la persona la escriba', async () => {
    const outcome = await runTool('connect_api', { name: 'Stock', baseUrl: 'https://api.example.com', authHeader: 'X-Api-Key' }, ctx);
    const { connectionId } = JSON.parse(outcome.content);
    expect(outcome.card).toEqual({ kind: 'key', connectionId, name: 'Stock', header: 'X-Api-Key' });
    const connection = snapshot.apiConnections.find((item) => item.id === connectionId)!;
    expect(connection).toMatchObject({ authHeader: 'X-Api-Key', secretSet: false });
    // Mientras falta la clave, el resumen lo dice.
    const overview = JSON.parse((await runTool('get_overview', {}, ctx)).content);
    expect(overview.apiConnections.find((item: { id: string }) => item.id === connectionId).key).toContain('missing');

    // La tarjeta guarda la cabecera y la clave juntas.
    await api.saveApiConnection(connectionId, { name: 'Stock', baseUrl: connection.baseUrl, authHeader: 'X-Api-Key', secret: 'clave' });
    await ctx.refresh();
    expect(snapshot.apiConnections.find((item) => item.id === connectionId)).toMatchObject({ authHeader: 'X-Api-Key', secretSet: true });
  });

  it('solo busca endpoints en el servidor de la conexión', async () => {
    const outcome = await runTool('find_api_endpoints', { connectionId: 'api-catalog', url: 'https://otro.example.com/openapi.json' }, ctx);
    expect(outcome.isError).toBe(true);
    expect(outcome.content).toContain("connection's server");
  });

  it('una herramienta que no existe o datos raros vuelven como error, sin lanzar', async () => {
    expect((await runTool('delete_flow', { flowId: 'f-bakery' }, ctx)).isError).toBe(true);
    expect((await runTool('create_bot', { name: 'X', flowId: 'f-bakery', service: 'fax' }, ctx)).isError).toBe(true);
    expect((await runTool('test_flow', { flowId: 'f-bakery', messages: 'hola' }, ctx)).isError).toBe(true);
  });

  it('prueba un flujo con mensajes', async () => {
    await runTool('update_flow', { flowId: 'f-cakes', version: version('f-cakes'), definition: draft }, ctx);
    const outcome = await runTool('test_flow', { flowId: 'f-cakes', messages: ['Tortas'] }, ctx);
    const { transcript } = JSON.parse(outcome.content);
    expect(transcript.filter((line: { from: string }) => line.from === 'bot').map((line: { text: string }) => line.text)).toEqual([
      'Hola, ¿qué buscás?\n\n1. Tortas',
      'Tenemos de chocolate y de limón.',
    ]);
  });
});

describe('schemaFields', () => {
  it('lista los campos como rutas', () => {
    expect(
      schemaFields({
        type: 'object',
        fields: [
          { name: 'total', schema: { type: 'number' } },
          { name: 'items', schema: { type: 'array', items: { type: 'object', fields: [{ name: 'name', schema: { type: 'string' } }] } } },
        ],
      }),
    ).toEqual(['total (number)', 'items[].name (string)']);
    expect(schemaFields(null)).toEqual([]);
  });
});

describe('placeNodes', () => {
  it('conserva posiciones previas y ordena el resto por columnas', () => {
    const definition = {
      start: 'a',
      nodes: {
        a: { message: 'A', options: [{ label: 'B', next: 'b' }, { label: 'C', next: 'c' }] },
        b: { message: 'B', options: [] },
        c: { message: 'C', options: [] },
        suelto: { message: 'Suelto', options: [] },
      },
    } as unknown as FlowDefinition;
    const previous = { start: 'a', nodes: { a: { message: 'A', options: [], position: { x: 10, y: 20 } } } } as FlowDefinition;
    const placed = placeNodes(definition, previous);
    expect(placed.nodes.a.position).toEqual({ x: 10, y: 20 });
    expect(placed.nodes.b.position).toEqual({ x: 340, y: 0 });
    expect(placed.nodes.c.position).toEqual({ x: 340, y: 200 });
    expect(placed.nodes.suelto.position).toEqual({ x: 680, y: 0 });
  });
});

describe('wholeRounds', () => {
  const user = { role: 'user' as const, content: 'hola' };
  const ask = { role: 'assistant' as const, content: '', toolCalls: [{ id: 'a', name: 'get_overview', input: {} }, { id: 'b', name: 'get_flow', input: {} }] };
  const result = (id: string) => ({ role: 'tool' as const, toolCallId: id, content: '{}' });

  it('no guarda un turno con herramientas que no tiene todos sus resultados', () => {
    expect(wholeRounds([user, ask, result('a')])).toEqual([user]);
    expect(wholeRounds([user, ask])).toEqual([user]);
  });

  it('deja la charla como está cuando cada herramienta tiene su resultado', () => {
    const done = [user, ask, result('a'), result('b'), { role: 'assistant' as const, content: 'Listo.', toolCalls: [] }];
    expect(wholeRounds(done)).toEqual(done);
    expect(wholeRounds([user])).toEqual([user]);
  });
});

describe('asistente con más de una persona', () => {
  it('solo el dueño puede pedir un turno', () => {
    addTeam();
    const forbidden = () => backend.assistantTurn('u-bruno', 'ai-x', []);
    expect(forbidden).toThrowError(/owner/);
  });
});
