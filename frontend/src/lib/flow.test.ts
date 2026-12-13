import { describe, expect, it } from 'vitest';
import { normalizeDefinition, previewSteps } from './flow';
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
