import { describe, expect, it } from 'vitest';
import { backExits, flowPorts, normalizeDefinition, previewSteps } from './flow';
import type { FlowDefinition } from './types';

const position = { x: 0, y: 0 };

describe('previewSteps', () => {
  it('recorre el flujo desde el inicio y deja al final lo que no se alcanza', () => {
    const definition: FlowDefinition = {
      start: 'inicio',
      nodes: {
        suelto: { message: 'Nadie llega', options: [], position },
        persona: { message: 'Te paso con alguien', options: [], handoff: true, position },
        consulta: {
          kind: 'ai',
          connectionId: 'ai_1',
          message: 'Preguntá',
          instructions: '',
          knowledge: '',
          options: [{ label: 'Persona', next: 'persona' }],
          onError: null,
          position,
        },
        inicio: { message: 'Hola', options: [{ label: 'Consultas', next: 'consulta' }], position },
      },
    };
    const steps = previewSteps(definition);
    expect(steps.map((step) => step.id)).toEqual(['inicio', 'consulta', 'persona', 'suelto']);
    expect(steps[1]).toMatchObject({ kind: 'ai', exits: ['Persona → persona', 'Failed → (nothing)'] });
    expect(steps[2]).toMatchObject({ kind: 'message', handoff: true, exits: [] });
  });
});

describe('normalizeDefinition', () => {
  // Un GET guardado por la API o importado puede llegar sin body ni otros campos opcionales.
  const partial = {
    start: 'inicio',
    nodes: {
      inicio: { message: 'Hola', options: [{ label: 'Ver', next: 'buscar' }], position },
      buscar: { kind: 'api', connectionId: 'c1', method: 'GET', path: '/items', saveAs: 'r', onSuccess: 'fin', onError: 'fin', position },
      ia: { kind: 'ai', connectionId: 'c2', message: 'Hola', options: [], onError: null },
      fin: { message: 'Listo {{r.name}}', position },
    },
  } as unknown as FlowDefinition;

  it('completa los campos opcionales que faltan sin tocar los que están', () => {
    const { nodes } = normalizeDefinition(partial);
    expect(nodes.buscar).toMatchObject({ path: '/items', body: '', listPath: '', itemTemplate: '', maxItems: 1, sampleResponse: '', onEmpty: null });
    expect(nodes.ia).toMatchObject({ instructions: '', knowledge: '', position: { x: 0, y: 0 } });
    expect(nodes.fin).toMatchObject({ message: 'Listo {{r.name}}', options: [] });
    expect(partial.nodes.buscar).not.toHaveProperty('body');
  });
});

describe('vuelta al inicio y salidas que vuelven atrás', () => {
  const definition: FlowDefinition = {
    start: 'inicio',
    nodes: {
      inicio: { message: 'Hola', options: [{ label: 'Menú', next: 'menu' }], position },
      menu: {
        message: 'Elegí',
        options: [
          { label: 'Inicio', next: 'inicio' },
          { label: 'Otra vez', next: 'menu' },
          { label: 'Más', next: 'mas' },
          { label: 'Reiniciar', next: 'reiniciar' },
        ],
        position,
      },
      mas: { message: 'Más', options: [{ label: 'Atrás', next: 'menu' }], position },
      reiniciar: { kind: 'goto', mode: 'restart', message: '', position },
    },
  };

  it('marca las salidas al inicio y a un paso del camino recorrido, no las que se juntan', () => {
    expect([...backExits(definition)].sort()).toEqual(['mas:opt-0', 'menu:opt-0', 'menu:opt-1']);
    // Dos caminos que llegan al mismo paso, o un hermano que lleva a otro, van hacia adelante.
    const merge: FlowDefinition = {
      start: 'inicio',
      nodes: {
        inicio: { message: 'Hola', options: [{ label: 'A', next: 'a' }, { label: 'Gracias', next: 'gracias' }], position },
        a: { message: 'A', options: [{ label: 'Confirmar', next: 'confirmar' }, { label: 'B', next: 'b' }], position },
        b: { message: 'B', options: [], position },
        confirmar: { message: 'Ok', options: [{ label: 'Fin', next: 'gracias' }, { label: 'B', next: 'b' }], position },
        gracias: { message: 'Gracias', options: [], position },
      },
    };
    expect(backExits(merge).size).toBe(0);
  });

  it('una vuelta al inicio no tiene salidas y se resume con su modo', () => {
    expect(flowPorts(definition.nodes.reiniciar)).toEqual([]);
    const step = previewSteps(definition).find((item) => item.id === 'reiniciar');
    expect(step).toMatchObject({ kind: 'goto', exits: ['Start over, clearing saved answers → inicio'] });
  });

  it('al normalizar deja solo los campos de la vuelta', () => {
    const raw = { kind: 'goto', mode: 'start', options: [{ label: 'x', next: 'inicio' }], message: 3 } as unknown as FlowDefinition['nodes'][string];
    expect(normalizeDefinition({ start: 'inicio', nodes: { volver: raw } }).nodes.volver).toEqual({
      kind: 'goto',
      mode: 'start',
      message: '',
      position: { x: 0, y: 0 },
    });
  });
});
