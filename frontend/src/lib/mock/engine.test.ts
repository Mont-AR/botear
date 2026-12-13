import { describe, expect, it } from 'vitest';
import type { AiNode, ApiNode, FlowDefinition, MessageNode } from '../types';
import { DEMO_AI_REPLY, MAX_KNOWLEDGE_LENGTH, buildBody, buildPath, fillTemplate, renderNode, stepFlow, validateFlow } from './engine';

const position = { x: 0, y: 0 };
const message = (flow: FlowDefinition, id: string) => flow.nodes[id] as MessageNode;
const definition = (): FlowDefinition => ({
  start: 'inicio',
  nodes: {
    inicio: {
      message: 'Hola',
      options: [
        { label: 'Horarios', next: 'horarios' },
        { label: 'Contacto', next: 'contacto' },
      ],
      position,
    },
    horarios: { message: 'De 9 a 18', options: [], position },
    contacto: { message: 'Escribinos', options: [], position },
  },
});

describe('validateFlow', () => {
  it('acepta un flujo completo', () => {
    expect(validateFlow(definition())).toEqual([]);
  });

  it('exige que el inicio exista', () => {
    expect(validateFlow({ ...definition(), start: 'nada' })).toHaveLength(1);
  });

  it('exige al menos una opción en el inicio', () => {
    const flow = definition();
    message(flow, 'inicio').options = [];
    const nodes = validateFlow(flow).map((issue) => issue.message);
    expect(nodes).toContain('The start message needs at least one option.');
  });

  it('detecta opciones sin texto o sin respuesta', () => {
    const flow = definition();
    message(flow, 'inicio').options[0] = { label: ' ', next: null };
    const messages = validateFlow(flow).map((issue) => issue.message);
    expect(messages).toContain('Option 1 has no text.');
    expect(messages).toContain('Option 1 has no connected reply.');
  });

  it('detecta mensajes que no se pueden alcanzar', () => {
    const flow = definition();
    message(flow, 'inicio').options.pop();
    expect(validateFlow(flow)).toEqual([
      { nodeId: 'contacto', message: "This step can't be reached from the start." },
    ]);
  });

  it('detecta mensajes demasiado largos', () => {
    const flow = definition();
    message(flow, 'horarios').message = 'x'.repeat(4001);
    expect(validateFlow(flow)[0].nodeId).toBe('horarios');
  });
});

describe('stepFlow', () => {
  it('sin estado envía el mensaje de inicio con opciones numeradas', () => {
    const result = stepFlow(definition(), { nodeId: null }, 'hola');
    expect(result.state.nodeId).toBe('inicio');
    expect(result.replies[0]).toBe('Hola\n\n1. Horarios\n2. Contacto');
  });

  it('avanza por número o por texto, sin distinguir mayúsculas', () => {
    expect(stepFlow(definition(), { nodeId: 'inicio' }, '2').state.nodeId).toBe('contacto');
    expect(stepFlow(definition(), { nodeId: 'inicio' }, ' HORARIOS ').state.nodeId).toBe('horarios');
  });

  it('repite el nodo si no reconoce la respuesta', () => {
    const result = stepFlow(definition(), { nodeId: 'inicio' }, 'quiero pizza');
    expect(result.state.nodeId).toBe('inicio');
    expect(result.replies[0]).toContain('1. Horarios');
    expect(stepFlow(definition(), { nodeId: 'inicio' }, '9').state.nodeId).toBe('inicio');
  });

  it('después de un nodo final vuelve al inicio', () => {
    expect(stepFlow(definition(), { nodeId: 'horarios' }, 'gracias').state.nodeId).toBe('inicio');
  });

  it('si el nodo actual ya no existe vuelve al inicio', () => {
    expect(stepFlow(definition(), { nodeId: 'borrado' }, '1').state.nodeId).toBe('inicio');
  });

  it('un nodo final se muestra sin lista', () => {
    expect(renderNode(message(definition(), 'horarios'))).toBe('De 9 a 18');
  });
});

const search: ApiNode = {
  kind: 'api',
  connectionId: 'api-1',
  method: 'GET',
  path: '/items?zone={{zone}}',
  body: '',
  saveAs: 'found',
  listPath: 'items',
  itemTemplate: '{{title}}',
  maxItems: 2,
  sampleResponse: JSON.stringify({ items: [{ title: 'A' }, { title: 'B' }, { title: 'C' }], secret: { key: 'x' } }),
  onSuccess: 'ok',
  onEmpty: 'none',
  onError: 'fail',
  position,
};

const apiFlow = (changes: Partial<ApiNode> = {}): FlowDefinition => ({
  start: 'start',
  nodes: {
    start: { message: 'Hola', saveAs: 'kind', options: [{ label: 'Alquilar', value: 'rent', next: 'zone' }], position },
    zone: { message: '¿Zona?', options: [], saveAs: 'zone', freeText: { next: 'search' }, position },
    search: { ...search, ...changes },
    ok: { message: '{{found.count}} en {{zone}} ({{kind}}):\n{{found.list}}', options: [], position },
    none: { message: 'Nada en {{zone}}', options: [], position },
    fail: { message: 'Falló', options: [], handoff: true, position },
  },
});

const run = (flow: FlowDefinition, mode: 'sample' | 'empty' | 'error' = 'sample') => {
  const first = stepFlow(flow, { nodeId: null }, 'hola', mode);
  const second = stepFlow(flow, first.state, '1', mode);
  return stepFlow(flow, second.state, 'Palermo', mode);
};

describe('llamadas a APIs', () => {
  it('un flujo completo es válido', () => {
    expect(validateFlow(apiFlow())).toEqual([]);
  });

  it('guarda la respuesta, el valor de la opción y muestra la lista con su tope', () => {
    const result = run(apiFlow());
    expect(result.replies[0]).toBe('3 en Palermo (rent):\nA\n\nB');
    expect(result.trace[0]).toContain('GET /items?zone=Palermo');
    expect(result.handoff).toBe(false);
  });

  it('una lista vacía va a "sin resultados" y un fallo a su salida', () => {
    expect(run(apiFlow(), 'empty').replies[0]).toBe('Nada en Palermo');
    const failed = run(apiFlow(), 'error');
    expect(failed.replies[0]).toBe('Falló');
    expect(failed.handoff).toBe(true);
  });

  it('también vacía una lista anidada', () => {
    expect(run(apiFlow({ listPath: 'data.items' }), 'empty').replies[0]).toBe('Nada en Palermo');
  });

  it('una respuesta con otra forma es un fallo, no una lista vacía', () => {
    expect(run(apiFlow({ sampleResponse: '{"items":"x"}' })).replies[0]).toBe('Falló');
  });

  it('los valores del contacto no pueden cambiar la ruta', () => {
    expect(buildPath('/items/{{zone}}?a={{zone}}', { zone: '../admin?x=1&y' })).toBe(
      '/items/..%2Fadmin%3Fx%3D1%26y?a=..%2Fadmin%3Fx%3D1%26y',
    );
  });

  it('los valores del contacto no pueden cambiar el JSON', () => {
    const body = buildBody('{"zone":"{{zone}}"}', { zone: 'x","admin":"true' });
    expect(JSON.parse(body)).toEqual({ zone: 'x","admin":"true' });
  });

  it('un dato con {{...}} no se vuelve a expandir ni lee propiedades heredadas', () => {
    expect(fillTemplate('{{a}}', { a: '{{b}}', b: 'secreto' })).toBe('{{b}}');
    expect(fillTemplate('[{{a.constructor}}][{{__proto__}}]', { a: {} })).toBe('[][]');
  });

  it('recorta un mensaje que supera el límite', () => {
    const flow = apiFlow({ sampleResponse: JSON.stringify({ items: [{ title: 'x'.repeat(5000) }] }) });
    expect(run(flow).replies[0].length).toBe(4000);
  });

  it('valida la ruta, las variables, la respuesta de ejemplo y las salidas', () => {
    const messages = (changes: Partial<ApiNode>) => validateFlow(apiFlow(changes)).map((issue) => issue.message);
    expect(messages({ path: 'https://evil.example.com' }).join()).toContain('must start with /');
    expect(messages({ path: '//evil.example.com' }).join()).toContain('must start with /');
    expect(messages({ path: '/a/../b' }).join()).toContain('must start with /');
    expect(messages({ path: '/x?a={{nada}}' }).join()).toContain('“nada”');
    expect(messages({ sampleResponse: '{mal' }).join()).toContain('valid JSON');
    expect(messages({ connectionId: '' }).join()).toContain('connection');
    expect(messages({ onError: null }).join()).toContain('“Failed”');
  });

  it('rechaza llamadas en ciclo', () => {
    const flow = apiFlow({ onError: 'search' });
    expect(validateFlow(flow).map((issue) => issue.message).join()).toContain('API calls');
  });

  it('no se cuelga con un flujo que empieza en una llamada', () => {
    const flow = apiFlow({ onSuccess: 'search', onEmpty: 'search', onError: 'search' });
    flow.start = 'search';
    expect(stepFlow(flow, { nodeId: null }, 'hola').replies).toEqual([]);
  });

  it('una respuesta libre requiere variable y siguiente paso', () => {
    const flow = apiFlow();
    message(flow, 'zone').saveAs = undefined;
    message(flow, 'zone').freeText = { next: null };
    const text = validateFlow(flow).map((issue) => issue.message).join();
    expect(text).toContain('variable');
    expect(text).toContain('next step');
  });

  it('un nodo final con derivación vuelve a empezar al devolverla', () => {
    const flow = apiFlow();
    expect(stepFlow(flow, { nodeId: 'fail', variables: { zone: 'x' } }, 'hola').state).toEqual({ nodeId: 'start', variables: {} });
  });
});

const aiFlow = (): FlowDefinition => ({
  start: 'ia',
  nodes: {
    ia: {
      kind: 'ai',
      connectionId: 'ai_1',
      message: '¿En qué te ayudo?',
      instructions: 'Respondé corto.',
      knowledge: 'Abrimos de 9 a 18.',
      options: [{ label: 'Hablar con un asesor', next: 'asesor' }],
      onError: 'falla',
      position,
    } satisfies AiNode,
    asesor: { message: 'Te paso con una persona.', options: [], handoff: true, position },
    falla: { message: 'No pude responder.', options: [], position },
  },
});

describe('pasos de IA', () => {
  it('un flujo que empieza con la IA es válido', () => {
    expect(validateFlow(aiFlow())).toEqual([]);
  });

  it('pide conexión, mensaje, salidas completas y respeta los límites', () => {
    const flow = aiFlow();
    const node = flow.nodes.ia as AiNode;
    node.connectionId = '';
    node.message = ' ';
    node.knowledge = 'x'.repeat(MAX_KNOWLEDGE_LENGTH + 1);
    node.options = [{ label: '', next: 'nada' }];
    node.onError = null;
    const text = validateFlow(flow).map((issue) => issue.message).join('\n');
    expect(text).toContain('Choose an AI connection.');
    expect(text).toContain('starts the conversation');
    expect(text).toContain('information is over');
    expect(text).toContain('Option 1 has no text.');
    expect(text).toContain('Option 1 has no connected reply.');
    expect(text).toContain('“Failed” has no next step.');
  });

  it('una opción elegida por número o texto no pasa por la IA', () => {
    const flow = aiFlow();
    const first = stepFlow(flow, { nodeId: null, variables: {} }, '');
    expect(first.replies[0]).toContain('¿En qué te ayudo?');
    expect(first.state.nodeId).toBe('ia');
    const byNumber = stepFlow(flow, first.state, '1');
    expect(byNumber).toMatchObject({ state: { nodeId: 'asesor' }, handoff: true, trace: [] });
    expect(stepFlow(flow, first.state, 'hablar con un asesor').state.nodeId).toBe('asesor');
  });

  it('el resto lo responde la IA y se queda en el paso', () => {
    const flow = aiFlow();
    const result = stepFlow(flow, { nodeId: 'ia', variables: {} }, '¿Qué horario tienen?');
    expect(result).toMatchObject({ state: { nodeId: 'ia' }, replies: [DEMO_AI_REPLY], handoff: false, trace: ['AI → sample answer'] });
    expect(result.options).toEqual(['Hablar con un asesor']);
  });

  it('si la IA falla sigue por “Failed”', () => {
    const result = stepFlow(aiFlow(), { nodeId: 'ia', variables: {} }, 'hola', 'error');
    expect(result.state.nodeId).toBe('falla');
    expect(result.replies).toEqual(['No pude responder.']);
    expect(result.trace[0]).toBe('AI → simulated failure');
  });
});

describe('flujos con campos opcionales sin completar', () => {
  const definition = {
    start: 'inicio',
    nodes: {
      inicio: { message: 'Hola', options: [{ label: 'Ver', next: 'buscar' }], position: { x: 0, y: 0 } },
      buscar: {
        kind: 'api',
        connectionId: 'c1',
        method: 'GET',
        path: '/items',
        saveAs: 'r',
        listPath: '.',
        itemTemplate: '{{name}}',
        sampleResponse: '[{"name":"Uno"},{"name":"Dos"}]',
        onSuccess: 'fin',
        onEmpty: 'fin',
        onError: 'fin',
        position: { x: 0, y: 0 },
      },
      fin: { message: 'Hay {{r.count}}', options: [], position: { x: 0, y: 0 } },
    },
  } as unknown as FlowDefinition;

  it('valida un paso de API sin body sin fallar', () => {
    expect(() => validateFlow(definition)).not.toThrow();
    expect(validateFlow(definition)).toEqual([]);
  });

  it('lo recorre en el chat de prueba', () => {
    const first = stepFlow(definition, { nodeId: null }, 'hola');
    const result = stepFlow(definition, first.state, '1');
    expect(result.replies.at(-1)).toContain('Hay 2');
  });
});

describe('vuelta al inicio', () => {
  const gotoFlow = (mode: 'start' | 'restart', text = ''): FlowDefinition => ({
    start: 'inicio',
    nodes: {
      inicio: { message: 'Hola {{nombre}}', options: [{ label: 'Empezar', next: 'nombre' }], position },
      nombre: { message: '¿Cómo te llamás?', options: [], saveAs: 'nombre', freeText: { next: 'menu' }, position },
      menu: { message: 'Listo {{nombre}}', options: [{ label: 'Volver', next: 'volver' }], position },
      volver: { kind: 'goto', mode, message: text, position },
    },
  });
  const talk = (flow: FlowDefinition, ...inputs: string[]) => {
    let result = stepFlow(flow, { nodeId: null, variables: {} }, '');
    for (const input of inputs) result = stepFlow(flow, result.state, input);
    return result;
  };

  it('es válida con los dos modos y pide elegir uno', () => {
    expect(validateFlow(gotoFlow('start'))).toEqual([]);
    expect(validateFlow(gotoFlow('restart'))).toEqual([]);
    const broken = gotoFlow('start');
    (broken.nodes.volver as { mode: string }).mode = '';
    expect(validateFlow(broken).map((issue) => issue.message)).toContain('Choose whether to keep the saved answers.');
    expect(validateFlow({ ...gotoFlow('start'), start: 'volver' }).map((issue) => issue.message)).toContain('The flow has to start with a message.');
    expect(validateFlow(gotoFlow('start', 'Chau {{apodo}}')).map((issue) => issue.message)).toContain('No step saves the variable “apodo”.');
  });

  it('volver al inicio conserva lo guardado', () => {
    const result = talk(gotoFlow('start', 'Volvemos, {{nombre}}'), '1', 'Ana', '1');
    expect(result.state).toEqual({ nodeId: 'inicio', variables: { nombre: 'Ana' } });
    expect(result.replies).toEqual(['Volvemos, Ana', 'Hola Ana\n\n1. Empezar']);
    expect(result.trace).toEqual(['↩ Back to start']);
  });

  it('empezar de nuevo borra lo guardado', () => {
    const result = talk(gotoFlow('restart', 'Chau {{nombre}}'), '1', 'Ana', '1');
    expect(result.state).toEqual({ nodeId: 'inicio', variables: {} });
    expect(result.replies).toEqual(['Chau Ana', 'Hola \n\n1. Empezar']);
    expect(result.trace).toEqual(['↺ Start over: saved answers cleared']);
  });

  it('sin mensaje solo envía el inicio, y un inicio que vuelve no se cuelga', () => {
    expect(talk(gotoFlow('start'), '1', 'Ana', '1').replies).toHaveLength(1);
    const loop = stepFlow({ ...gotoFlow('start', 'Otra vez'), start: 'volver' }, { nodeId: null, variables: {} }, '');
    expect(loop.state.nodeId).toBeNull();
    expect(loop.replies).toEqual(['Otra vez']);
  });
});
