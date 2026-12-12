import { describe, expect, it } from 'vitest';
import { previewSteps } from './flow';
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
