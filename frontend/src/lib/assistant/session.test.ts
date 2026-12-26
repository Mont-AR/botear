// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AssistantMessage, AssistantTurn, Snapshot } from '../types';

const ai = (id: string, name: string) => ({ id, name, provider: 'openai', model: `modelo-${id}`, baseUrl: 'https://x', secretSet: true, maxTokens: 0, thinking: '', effort: '' });

type Asked = { connectionId: string; tools: string[]; messages: AssistantMessage[] };

/** Una sesión nueva contra la demo, con las IA y las tareas que pide la prueba y los turnos ya escritos. Un texto es un error. */
async function start(tasks: Partial<Snapshot['aiTasks']> = {}, turns: (Partial<AssistantTurn> | string)[] = []) {
  vi.resetModules();
  const { api, ApiError } = await import('../api');
  const { store } = await import('../store.svelte');
  const { assistant } = await import('./session.svelte');
  const config = { connections: [ai('a', 'Gemini'), ai('b', 'GLM')], tasks };
  const snapshot = api.snapshot;
  vi.spyOn(api, 'snapshot').mockImplementation(async () => ({
    ...(await snapshot()),
    aiConnections: config.connections as never,
    aiTasks: { assistant: '', flows: '', setup: '', replies: '', ...config.tasks },
  }));
  const asked: Asked[] = [];
  vi.spyOn(api, 'assistantTurn').mockImplementation(async (connectionId, input) => {
    asked.push({ connectionId, tools: input.tools.map((tool) => tool.name), messages: structuredClone(input.messages) });
    const turn = turns.shift();
    if (typeof turn === 'string') throw new ApiError('invalid', turn);
    return { text: 'Listo', toolCalls: [], ...turn };
  });
  await store.init();
  assistant.sync();
  const say = async (text: string) => {
    expect(assistant.send(text)).toBe(true);
    await vi.waitFor(() => { if (assistant.running) throw new Error('sigue trabajando'); }, { timeout: 4000 });
  };
  return { api, store, assistant, asked, config, say };
}

const call = (name: string, input: Record<string, unknown>) => ({ text: '', toolCalls: [{ id: `c_${name}`, name, input }] });

afterEach(() => {
  vi.restoreAllMocks();
  sessionStorage.clear();
  localStorage.clear();
});

describe('charlas anteriores', () => {
  it('"New chat" guarda la charla y se puede volver a ella', async () => {
    const { assistant, asked, say } = await start();
    await say('Primera charla');
    assistant.reset();
    expect(assistant.started).toBe(false);
    expect(assistant.chats.map((chat) => chat.title)).toEqual(['Primera charla']);

    await say('Segunda charla');
    assistant.resume(assistant.chats[0].id);
    expect(assistant.entries.map((entry) => 'text' in entry && entry.text)).toEqual(['Primera charla', 'Listo']);
    expect(assistant.chats.map((chat) => chat.title)).toEqual(['Segunda charla']);

    // El modelo recibe la charla recuperada, no la otra.
    await say('Sigo');
    const sent = JSON.stringify(asked.at(-1)!.messages);
    expect(sent).toContain('Primera charla');
    expect(sent).not.toContain('Segunda charla');
  });

  it('siguen al recargar la pestaña y se borran al salir', async () => {
    const first = await start();
    await first.say('Hola');
    first.assistant.reset();
    const second = await start();
    expect(second.assistant.chats).toHaveLength(1);
    second.assistant.discard();
    expect((await start()).assistant.chats).toHaveLength(0);
  });

  it('si la conexión ya no existe, la charla sigue con otra y sin lo firmado por la anterior', async () => {
    const { assistant, asked, config, store, say } = await start({}, [{ text: 'Uno', raw: { firma: 1 } }]);
    await say('Hola');
    config.connections = [ai('b', 'GLM')];
    await store.refresh();
    assistant.sync();
    expect(assistant.chats).toHaveLength(1);
    assistant.resume(assistant.chats[0].id);
    await say('Sigo');
    expect(asked.at(-1)!.connectionId).toBe('b');
    expect(JSON.stringify(asked.at(-1)!.messages)).not.toContain('firma');
  });
});

describe('una IA para cada tarea', () => {
  it('sin elegir, la primera hace todo y firma lo que agrega', async () => {
    const { assistant, asked, store, say } = await start({}, [
      call('add_api_endpoint', { connectionId: 'api-catalog', method: 'GET', path: '/nuevo', description: 'x' }),
    ]);
    await say('Agregá el endpoint');
    expect(asked.every((item) => item.connectionId === 'a')).toBe(true);
    expect(asked[0].tools).toContain('create_flow');
    expect(asked[0].tools.some((name) => name.startsWith('delegate'))).toBe(false);
    expect(assistant.connectionId).toBe('a');
    const endpoint = store.data.apiConnections[0].endpoints.find((item) => item.path === '/nuevo');
    expect(endpoint?.addedBy).toBe('Gemini (modelo-a)');
  });

  it('el asistente le pasa las conexiones a la IA elegida, y queda a su nombre', async () => {
    const { asked, store, say } = await start({ assistant: 'a', setup: 'b' }, [
      call('delegate_setup', { instructions: 'Agregá GET /nuevo a api-catalog' }),
      call('add_api_endpoint', { connectionId: 'api-catalog', method: 'GET', path: '/nuevo', description: 'x' }),
      { text: 'Agregué /nuevo' },
      { text: 'Ya está' },
    ]);
    await say('Agregá el endpoint');
    expect(asked.map((item) => item.connectionId)).toEqual(['a', 'b', 'b', 'a']);
    expect(asked[0].tools).not.toContain('add_api_endpoint');
    expect(asked[0].tools).toContain('create_flow');
    expect(asked[1].tools).toContain('add_api_endpoint');
    expect(asked[1].tools).not.toContain('create_flow');
    expect(asked[1].messages).toEqual([{ role: 'user', content: 'Agregá GET /nuevo a api-catalog' }]);
    expect(asked[3].messages.at(-1)).toMatchObject({ role: 'tool', content: 'Agregué /nuevo' });
    expect(store.data.apiConnections[0].endpoints.find((item) => item.path === '/nuevo')?.addedBy).toBe('GLM (modelo-b)');
  });

  it('una IA no puede usar las herramientas que le tocan a otra', async () => {
    const { asked, store, say } = await start({ setup: 'b' }, [
      call('add_api_endpoint', { connectionId: 'api-catalog', method: 'GET', path: '/nuevo', description: 'x' }),
    ]);
    await say('Agregá el endpoint');
    expect(asked[1].messages.at(-1)).toMatchObject({ role: 'tool', isError: true });
    expect(store.data.apiConnections[0].endpoints.some((item) => item.path === '/nuevo')).toBe(false);
  });

  it('si la otra IA falla, el asistente se entera y puede contarlo', async () => {
    const { asked, assistant, say } = await start({ flows: 'b' }, [call('delegate_flows', { instructions: 'Un flujo' }), 'Sin saldo']);
    await say('Armá un flujo');
    expect(asked.at(-1)!.messages.at(-1)).toMatchObject({ role: 'tool', isError: true, content: expect.stringContaining('Sin saldo') });
    expect(assistant.running).toBe(false);
  });
});

describe('qué IA empieza una charla', () => {
  it('la del asistente, salvo que la persona elija otra en la barra', async () => {
    const { assistant, config, store } = await start({ assistant: 'b' });
    expect(assistant.connectionId).toBe('b');
    config.tasks = { assistant: 'a' };
    await store.refresh();
    assistant.sync();
    expect(assistant.connectionId).toBe('a');
    assistant.useConnection('b');
    assistant.sync();
    assistant.reset();
    expect(assistant.connectionId).toBe('b');
  });
});
