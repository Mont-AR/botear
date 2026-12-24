import { beforeEach, describe, expect, it } from 'vitest';
import { ApiError, backend } from './backend';
import { DEMO_OPENAPI } from './seed';
import type { FlowDefinition } from '../types';

const OWNER = 'u-ana';

const code = (run: () => unknown) => {
  try {
    run();
  } catch (error) {
    return (error as ApiError).code;
  }
  return null;
};

beforeEach(() => backend.reset());

describe('conexión del bot', () => {
  const complete = {
    values: { phoneNumberId: '123', wabaId: '456' },
    secrets: { accessToken: 'token-secreto', appSecret: 'app-secreto' },
  };
  const bot = () => backend.snapshot(OWNER).bots.find((item) => item.id === 'b-support')!;

  it('un bot nuevo arranca sin conectar y con su servicio', () => {
    const created = backend.createBot(OWNER, { name: 'Nuevo', flowId: 'f-cakes', service: 'whatsapp' });
    expect(created.service).toBe('whatsapp');
    expect(created.connection.status).toBe('not_configured');
  });

  it('un bot no puede usar un flujo de ejemplo', () => {
    const input = { name: 'Nuevo', flowId: 'ex-salon', service: 'whatsapp' as const };
    expect(code(() => backend.createBot(OWNER, input))).toBe('invalid');
  });

  it('con los datos obligatorios queda sin probar, y se puede probar', () => {
    expect(code(() => backend.testBotConnection(OWNER, 'b-support'))).toBe('invalid');
    backend.saveBotConnection(OWNER, 'b-support', complete);
    expect(bot().connection.status).toBe('untested');
    backend.testBotConnection(OWNER, 'b-support');
    expect(bot().connection.status).toBe('connected');
  });

  it('guardar cambios vuelve a pedir la prueba', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    backend.testBotConnection(OWNER, 'b-support');
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, wabaId: '789' }, secrets: {} });
    expect(bot().connection.status).toBe('untested');
  });

  it('nunca devuelve el valor de un secreto, y uno vacío conserva el anterior', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    backend.saveBotConnection(OWNER, 'b-support', { values: complete.values, secrets: { accessToken: '' } });
    expect(bot().connection.secretsSet).toEqual(['accessToken', 'appSecret']);
    expect(JSON.stringify(backend.snapshot(OWNER))).not.toContain('secreto');
  });

  it('el token del webhook lo genera Botear y no se puede cambiar', () => {
    const created = backend.createBot(OWNER, { name: 'Nuevo', flowId: 'f-cakes', service: 'whatsapp' });
    const other = backend.createBot(OWNER, { name: 'Otro', flowId: 'f-cakes', service: 'whatsapp' });
    expect(created.connection.webhookToken).toMatch(/^[0-9a-f]{48}$/);
    expect(other.connection.webhookToken).not.toBe(created.connection.webhookToken);
    backend.saveBotConnection(OWNER, created.id, { values: { ...complete.values, webhookToken: 'mio' }, secrets: complete.secrets });
    const saved = backend.snapshot(OWNER).bots.find((item) => item.id === created.id)!;
    expect(saved.connection.webhookToken).toBe(created.connection.webhookToken);
    expect(saved.connection.values).toEqual(complete.values);
  });

  it('el teléfono se lee del servicio al probar, y otro número lo borra', () => {
    backend.saveBotConnection(OWNER, 'b-support', complete);
    expect(bot().connection.address).toBeNull();
    backend.testBotConnection(OWNER, 'b-support');
    expect(bot().connection.address).toBeTruthy();
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, wabaId: '789' }, secrets: {} });
    expect(bot().connection.address).toBeTruthy();
    backend.saveBotConnection(OWNER, 'b-support', { values: { ...complete.values, phoneNumberId: '999' }, secrets: {} });
    expect(bot().connection.address).toBeNull();
  });

  it('valida el formato de los campos', () => {
    const values = { ...complete.values, phoneNumberId: 'abc' };
    expect(code(() => backend.saveBotConnection(OWNER, 'b-support', { values, secrets: {} }))).toBe('invalid');
  });
});

describe('ajustes', () => {
  it('guarda el nombre del negocio y la zona horaria', () => {
    const changes = { name: 'Otro nombre', timeZone: 'UTC' };
    expect(code(() => backend.updateSettings({ ...changes, name: ' ' }))).toBe('invalid');
    backend.updateSettings(changes);
    expect(backend.snapshot(OWNER).settings).toEqual(changes);
  });

  it('hay una sola persona y no hay equipo ni roles', () => {
    const snapshot = backend.snapshot(OWNER) as unknown as Record<string, unknown>;
    expect(snapshot.user).toEqual({ id: OWNER, name: 'Ana Ferreyra', email: 'ana@laespiga.demo' });
    expect(snapshot).not.toHaveProperty('members');
    expect(snapshot).not.toHaveProperty('roles');
    expect(snapshot).not.toHaveProperty('organization');
  });
});

const conversationOf = (id: string) => backend.snapshot(OWNER).conversations.find((item) => item.id === id)!;

describe('quién atiende', () => {
  it('responder toma la conversación', () => {
    backend.reply(OWNER, 'c-sofia', 'Hola');
    expect(conversationOf('c-sofia').handledBy).toBe('agent');
  });

  it('un mensaje rechazado por la ventana no toma la conversación', () => {
    backend.handBackConversation(OWNER, 'c-ramiro');
    const message = backend.reply(OWNER, 'c-ramiro', 'Hola');
    expect(message.status).toBe('failed');
    expect(conversationOf('c-ramiro').handledBy).toBe('bot');
  });

  it('el flujo que deriva deja la conversación esperando y el bot deja de responder', () => {
    backend.simulateInbound('c-sofia', 'hola');
    backend.simulateInbound('c-sofia', '3');
    expect(conversationOf('c-sofia').handledBy).toBe('waiting');
    const before = backend.snapshot(OWNER).messages.length;
    backend.simulateInbound('c-sofia', 'sigo acá');
    expect(backend.snapshot(OWNER).messages.length).toBe(before + 1);
  });

  it('al devolverla, el bot vuelve a responder', () => {
    backend.handBackConversation(OWNER, 'c-julian');
    expect(conversationOf('c-julian').handledBy).toBe('bot');
    const before = backend.snapshot(OWNER).messages.length;
    backend.simulateInbound('c-julian', 'hola');
    expect(backend.snapshot(OWNER).messages.length).toBe(before + 2);
  });
});

describe('conexiones a la IA', () => {
  const input = { name: 'Asistente', provider: 'anthropic' as const, model: 'claude-opus-5-5', baseUrl: '', secret: 'sk-ant-secreta' };

  it('la clave nunca se devuelve', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    expect(saved).toMatchObject({ baseUrl: 'https://api.anthropic.com', secretSet: true });
    expect(JSON.stringify(backend.snapshot(OWNER).aiConnections)).not.toContain('sk-ant');
  });

  it('pide modelo, clave y, para LM Studio, la URL', () => {
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, model: '' }))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, model: 'claude opus' }))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, secret: '' }))).toBe('invalid');
    const local = { ...input, provider: 'lmstudio' as const, model: 'qwen3-4b', secret: '' };
    expect(code(() => backend.saveAiConnection(OWNER, null, local))).toBe('invalid');
    const saved = backend.saveAiConnection(OWNER, null, { ...local, baseUrl: 'http://host.docker.internal:1234/v1' });
    expect(saved.secretSet).toBe(false);
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...local, baseUrl: 'http://lm.example.com/v1' }))).toBe('invalid');
  });

  it('Gemini, Groq y OpenRouter usan su URL y piden clave', () => {
    for (const [provider, host] of [['gemini', 'googleapis.com'], ['groq', 'api.groq.com'], ['openrouter', 'openrouter.ai']] as const) {
      expect(backend.saveAiConnection(OWNER, null, { ...input, provider, model: 'openai/gpt-oss-120b' }).baseUrl).toContain(host);
      expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, provider, model: 'x', secret: '' }))).toBe('invalid');
    }
  });

  it('cambiar de URL pide de nuevo la clave', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    const moved = { ...input, baseUrl: 'https://proxy.example.com', secret: '' };
    expect(code(() => backend.saveAiConnection(OWNER, saved.id, moved))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, saved.id, { ...input, name: 'Otro', secret: '' }))).toBeNull();
  });

  it('no se elimina si un flujo propio la usa', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    const flow = backend.createFlow(OWNER, 'Con IA');
    const definition = {
      start: 'ia',
      nodes: {
        ia: { kind: 'ai' as const, connectionId: saved.id, message: 'Hola', instructions: '', knowledge: '', options: [], onError: 'fin', position: { x: 0, y: 0 } },
        fin: { message: 'Chau', options: [], position: { x: 0, y: 0 } },
      },
    };
    backend.saveFlow(OWNER, flow.id, { name: flow.name, definition });
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBe('conflict');
    backend.deleteFlow(OWNER, flow.id);
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBeNull();
  });

  it('guarda las opciones avanzadas y valida lo que admite cada proveedor', () => {
    const saved = backend.saveAiConnection(OWNER, null, { ...input, model: 'claude-opus-5', maxTokens: 3000, thinking: 'off', effort: 'high' });
    expect(saved).toMatchObject({ maxTokens: 3000, thinking: 'off', effort: 'high' });
    expect(backend.saveAiConnection(OWNER, null, input)).toMatchObject({ maxTokens: 0, thinking: '', effort: '' });
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, thinking: 'off' }))).toBe('invalid');
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...input, maxTokens: 50 }))).toBe('invalid');
    const deepseek = { ...input, provider: 'deepseek' as const, model: 'deepseek-chat' };
    expect(code(() => backend.saveAiConnection(OWNER, null, { ...deepseek, effort: 'low' }))).toBe('invalid');
  });

  it('la demo lista modelos de Claude y DeepSeek, y para el resto pide escribirlo', () => {
    const claude = backend.listAiModels(OWNER, { id: null, provider: 'anthropic', baseUrl: '', secret: '' });
    expect(claude.models.map((item) => item.id)).toContain('claude-opus-5-5');
    expect(code(() => backend.listAiModels(OWNER, { id: null, provider: 'openai', baseUrl: '', secret: 'k' }))).toBe('invalid');
  });

  it('la demo no llama al proveedor', () => {
    const saved = backend.saveAiConnection(OWNER, null, input);
    expect(code(() => backend.testAiConnection(OWNER, saved.id))).toBe('invalid');
    const messages = [{ role: 'user' as const, content: 'Una pizzería' }];
    expect(code(() => backend.flowAssistant(OWNER, saved.id, messages, null))).toBe('invalid');
    expect(code(() => backend.deleteAiConnection(OWNER, saved.id))).toBeNull();
  });
});

describe('conexiones a APIs', () => {
  const input = { name: 'CRM', baseUrl: 'https://crm.example.com/', authHeader: 'X-Key', secret: 'abc' };

  it('el secreto nunca se devuelve', () => {
    const saved = backend.saveApiConnection(OWNER, null, input);
    expect(saved.baseUrl).toBe('https://crm.example.com');
    expect(JSON.stringify(backend.snapshot(OWNER).apiConnections)).not.toContain('abc');
  });

  it('exige https salvo en la máquina local, y sin claves en la URL', () => {
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'http://crm.example.com' }))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'http://localhost:3000' }))).toBeNull();
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'https://crm.example.com?key=abc' }))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, null, { ...input, baseUrl: 'https://u:p@crm.example.com' }))).toBe('invalid');
  });

  it('cambiar de servidor pide de nuevo el secreto', () => {
    const saved = backend.saveApiConnection(OWNER, null, input);
    const moved = { ...input, baseUrl: 'https://otro.example.com', secret: '' };
    expect(code(() => backend.saveApiConnection(OWNER, saved.id, moved))).toBe('invalid');
    expect(code(() => backend.saveApiConnection(OWNER, saved.id, { ...moved, secret: 'nuevo' }))).toBeNull();
  });

  it('no se elimina si un flujo propio la usa', () => {
    const copy = backend.duplicateFlow(OWNER, 'ex-property');
    expect(code(() => backend.deleteApiConnection(OWNER, 'api-catalog'))).toBe('conflict');
    backend.deleteFlow(OWNER, copy.id);
    expect(code(() => backend.deleteApiConnection(OWNER, 'api-catalog'))).toBeNull();
  });

  describe('endpoints', () => {
    const endpoints = () => backend.snapshot(OWNER).apiConnections[0].endpoints;
    const pathsOf = () => endpoints().map((item) => `${item.method} ${item.path}`);
    const manual = { method: 'GET' as const, path: '/agents', description: '', responseExample: '' };

    it('se ven con su origen y lo que devuelven', () => {
      const endpoint = backend.snapshot(OWNER).apiConnections[0].endpoints[0];
      expect(endpoint).toMatchObject({ method: 'GET', path: '/properties', source: 'detected' });
      expect(endpoint.response?.type).toBe('object');
    });

    it('de un ejemplo guarda los tipos y nunca los valores', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, responseExample: '{"email":"secreto@example.com","age":30}' });
      const added = endpoints().find((item) => item.path === '/agents')!;
      expect(added.source).toBe('manual');
      expect(added.response).toEqual({
        type: 'object',
        fields: [
          { name: 'email', schema: { type: 'string' } },
          { name: 'age', schema: { type: 'number' } },
        ],
      });
      expect(JSON.stringify(backend.snapshot(OWNER).apiConnections)).not.toContain('secreto');
    });

    it('sin ejemplo queda sin especificar, y un ejemplo inválido se rechaza', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', null, manual);
      expect(endpoints().find((item) => item.path === '/agents')?.response).toBeNull();
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path: '/x', responseExample: '{nope' }))).toBe('invalid');
    });

    it('la ruta queda dentro de la conexión', () => {
      for (const path of ['agents', '//evil.com/x', 'https://evil.com', '/a/../b', '/a b', '/a#b', '/a\\b']) {
        expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path })), path).toBe('invalid');
      }
    });

    it('no se repite el mismo método y ruta', () => {
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, path: '/properties' }))).toBe('conflict');
      expect(code(() => backend.saveApiEndpoint(OWNER, 'api-catalog', null, { ...manual, method: 'POST', path: '/properties' }))).toBeNull();
    });

    it('detectar reemplaza lo detectado y conserva lo cargado a mano', () => {
      const result = backend.detectApiEndpoints(OWNER, 'api-catalog', { document: DEMO_OPENAPI });
      expect(result).toEqual({ detected: 2, skipped: 1, url: null });
      expect(pathsOf().sort()).toEqual(['GET /properties', 'GET /zones', 'POST /contacts']);
      expect(endpoints().find((item) => item.path === '/zones')?.source).toBe('manual');
    });

    it('editar uno detectado lo vuelve propio y detectar ya no lo pisa', () => {
      backend.saveApiEndpoint(OWNER, 'api-catalog', 'ep-search', { method: 'GET', path: '/properties', description: 'Mía', responseExample: '[]' });
      backend.detectApiEndpoints(OWNER, 'api-catalog', { document: DEMO_OPENAPI });
      const own = endpoints().filter((item) => item.path === '/properties');
      expect(own).toHaveLength(1);
      expect(own[0]).toMatchObject({ description: 'Mía', source: 'manual' });
    });

    it('un documento inválido no borra nada', () => {
      const before = pathsOf();
      expect(code(() => backend.detectApiEndpoints(OWNER, 'api-catalog', { document: 'nope' }))).toBe('invalid');
      expect(code(() => backend.detectApiEndpoints(OWNER, 'api-catalog', { document: '{"a":1}' }))).toBe('invalid');
      expect(code(() => backend.detectApiEndpoints(OWNER, 'api-catalog', { url: 'https://pokeapi.co/api/v2' }))).toBe('not_found');
      expect(pathsOf()).toEqual(before);
    });

    it('detecta desde la URL de la conexión', () => {
      const result = backend.detectApiEndpoints(OWNER, 'api-catalog', { url: '' });
      expect(result).toEqual({ detected: 2, skipped: 1, url: 'https://api.example.com/openapi.json' });
      expect(pathsOf()).toContain('GET /properties');
    });

    it('una conexión nueva arranca sin endpoints y los conserva al editarla', () => {
      const saved = backend.saveApiConnection(OWNER, null, input);
      expect(saved.endpoints).toEqual([]);
      backend.saveApiEndpoint(OWNER, saved.id, null, manual);
      backend.saveApiConnection(OWNER, saved.id, { ...input, name: 'Otro', secret: '' });
      expect(backend.snapshot(OWNER).apiConnections.find((item) => item.id === saved.id)?.endpoints).toHaveLength(1);
    });
  });
});

describe('importar flujos', () => {
  it('crea un flujo nuevo y deja sin conexión los pasos que no son de acá', () => {
    const definition = {
      start: 'a',
      nodes: {
        a: { message: 'Hola', options: [{ label: 'x', next: 'b' }], position: { x: 0, y: 0 } },
        b: { kind: 'api', connectionId: 'api-catalog', method: 'GET', path: '/properties', position: { x: 1, y: 0 } },
        c: { kind: 'api', connectionId: 'api-de-otro', method: 'GET', path: '/x', position: { x: 2, y: 0 } },
      },
    } as unknown as FlowDefinition;
    const before = backend.snapshot(OWNER).flows.length;
    const { flow, clearedConnections } = backend.importFlow(OWNER, { name: ' Ventas ', description: 'D', definition });
    expect(flow).toMatchObject({ name: 'Ventas', description: 'D', isExample: false });
    expect(clearedConnections).toBe(1);
    const nodes = flow.definition.nodes as Record<string, { connectionId?: string }>;
    expect(nodes.b.connectionId).toBe('api-catalog');
    expect(nodes.c.connectionId).toBe('');
    expect(backend.snapshot(OWNER).flows).toHaveLength(before + 1);
    expect(code(() => backend.importFlow(OWNER, { name: 'X', description: '', definition: {} as FlowDefinition }))).toBe('invalid');
    expect(code(() => backend.importFlow(OWNER, { name: ' ', description: '', definition }))).toBe('invalid');
  });
});

describe('templates', () => {
  const input = {
    name: 'new_order',
    language: 'en_US',
    category: 'utility' as const,
    header: '',
    body: 'Hi {{1}}, thanks for your order.',
    footer: '',
    samples: { '1': 'Marta' },
    buttons: [],
  };

  it('un template nuevo queda en revisión, en la cuenta del bot', () => {
    expect(backend.createTemplate(OWNER, 'b-espiga', input)).toMatchObject({ status: 'pending', accountId: '200000000000001' });
  });

  it('sin cuenta conectada no se puede crear', () => {
    expect(code(() => backend.createTemplate(OWNER, 'b-support', input))).toBe('invalid');
  });

  it('nombre y contenido siguen las reglas de Meta', () => {
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, name: 'New Order' }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, samples: {} }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, body: '{{1}} is ready', samples: { '1': 'x' } }))).toBe('invalid');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, body: 'Hi {{2}}, thanks.', samples: { '2': 'x' } }))).toBe('invalid');
  });

  it('el nombre es único por idioma dentro de la cuenta', () => {
    backend.createTemplate(OWNER, 'b-espiga', input);
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', input))).toBe('conflict');
    expect(code(() => backend.createTemplate(OWNER, 'b-espiga', { ...input, language: 'es_AR' }))).toBeNull();
  });

  it('no se edita en revisión, y editar lo devuelve a revisión', () => {
    const { category, header, body, footer, samples, buttons } = input;
    const content = { category, header, body, footer, samples, buttons };
    expect(code(() => backend.updateTemplate(OWNER, 't-weekend', content))).toBe('conflict');
    backend.updateTemplate(OWNER, 't-order-ready', content);
    expect(backend.snapshot(OWNER).templates.find((item) => item.id === 't-order-ready')?.status).toBe('pending');
  });

  it('un aprobado no cambia de categoría', () => {
    const { header, body, footer, samples, buttons } = input;
    expect(code(() => backend.updateTemplate(OWNER, 't-order-ready', { category: 'marketing', header, body, footer, samples, buttons }))).toBe('invalid');
  });
});

describe('tokens del servidor MCP', () => {
  it('muestra el valor solo al crearlo y deja borrarlo', () => {
    const { token, value } = backend.createToken({ name: ' Claude Code ', expiresInDays: 30 });
    expect(value).toMatch(/^btr_[A-Za-z0-9_-]{43}$/);
    expect(token.name).toBe('Claude Code');
    expect(token.prefix).toBe(value.slice(0, 8));
    expect(JSON.stringify(backend.listTokens())).not.toContain(value);
    expect(() => backend.createToken({ name: ' ', expiresInDays: 0 })).toThrow('name');
    expect(() => backend.createToken({ name: 'x', expiresInDays: 400 })).toThrow('365');
    backend.deleteToken(token.id);
    expect(backend.listTokens().tokens.some((item) => item.id === token.id)).toBe(false);
    expect(() => backend.deleteToken(token.id)).toThrow();
  });
});

describe('guardar flujos con versión', () => {
  beforeEach(() => backend.reset());

  it('no guarda sobre una versión vieja y la versión siempre sube', () => {
    const flow = backend.createFlow(OWNER, 'Versiones');
    // El backend simulado devuelve el mismo objeto: se guardan los números.
    const v0 = flow.updatedAt;
    const v1 = backend.saveFlow(OWNER, flow.id, { name: 'A', definition: flow.definition, version: v0 }).updatedAt;
    const v2 = backend.saveFlow(OWNER, flow.id, { name: 'B', definition: flow.definition, version: v1 }).updatedAt;
    expect(v1).toBeGreaterThan(v0);
    expect(v2).toBeGreaterThan(v1);
    expect(code(() => backend.saveFlow(OWNER, flow.id, { name: 'C', definition: flow.definition, version: v1 }))).toBe('conflict');
    expect(backend.saveFlow(OWNER, flow.id, { name: 'D', definition: flow.definition }).name).toBe('D');
  });
});
