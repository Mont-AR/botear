// API `botear` para el código que manda el harness. Todas las llamadas pasan por __call, que
// solo acepta las rutas de la lista del servidor y agrega la identidad del token.
(function (global) {
  'use strict';
  const call = global.__call;
  const log = global.__log;
  delete global.__call;
  delete global.__log;

  class BotearError extends Error {
    constructor(message, status, code) {
      super(message);
      this.name = 'BotearError';
      this.status = status;
      this.code = code;
    }
  }

  const isRecord = (value) => typeof value === 'object' && value !== null && !Array.isArray(value);

  function request(name, id, body) {
    const text = call(name, id === undefined || id === null ? '' : String(id), body === undefined ? '' : JSON.stringify(body));
    const result = JSON.parse(text);
    if (!result.ok) throw new BotearError(result.message || 'The call failed.', result.status, result.code);
    return result.data;
  }

  function needID(id, what) {
    if (typeof id !== 'string' || !id) throw new BotearError(`Pass the ${what} id as a string.`, 400, 'invalid');
    return id;
  }

  function show(value) {
    if (typeof value === 'string') return value;
    if (value instanceof Error) return `${value.name}: ${value.message}`;
    try {
      const text = JSON.stringify(value, null, 2);
      return text === undefined ? String(value) : text;
    } catch (_) {
      return String(value);
    }
  }
  const write = (...args) => log(args.map(show).join(' '));

  global.console = { log: write, info: write, warn: write, error: write, debug: write };

  // ---- Flujos ----

  const summary = (flow) => ({
    id: flow.id,
    name: flow.name,
    description: flow.description,
    isExample: flow.isExample,
    updatedAt: flow.updatedAt,
  });

  const FLOW_FILE_FORMAT = 'botear-flow';
  const FLOW_FILE_VERSION = 1;
  const connectionKind = (node) => (isRecord(node) && (node.kind === 'api' || node.kind === 'ai') ? node.kind : null);

  function namedConnections() {
    return { api: connections.api(), ai: connections.ai() };
  }

  function definitionOf(flowOrDefinition) {
    if (typeof flowOrDefinition === 'string') return flows.get(flowOrDefinition).definition;
    if (isRecord(flowOrDefinition) && isRecord(flowOrDefinition.definition)) return flowOrDefinition.definition;
    if (isRecord(flowOrDefinition) && isRecord(flowOrDefinition.nodes)) return flowOrDefinition;
    throw new BotearError('Pass a flow id, a flow or a flow definition.', 400, 'invalid');
  }

  function parseFlowFile(input) {
    let data = input;
    if (typeof input === 'string') {
      try {
        data = JSON.parse(input);
      } catch (_) {
        throw new BotearError('The file must be a JSON flow exported from Botear.', 400, 'invalid');
      }
    }
    if (!isRecord(data)) throw new BotearError("This file doesn't have a Botear flow.", 400, 'invalid');
    if (data.format === FLOW_FILE_FORMAT && typeof data.version === 'number' && data.version > FLOW_FILE_VERSION) {
      throw new BotearError('This file comes from a newer Botear. Update Botear to import it.', 400, 'invalid');
    }
    const definition = isRecord(data.definition) ? data.definition : data;
    if (typeof definition.start !== 'string' || !isRecord(definition.nodes)) {
      throw new BotearError("This file doesn't have a Botear flow.", 400, 'invalid');
    }
    const named = {};
    if (isRecord(data.connections)) {
      for (const [id, value] of Object.entries(data.connections)) {
        if (isRecord(value) && (value.kind === 'api' || value.kind === 'ai') && typeof value.name === 'string') {
          named[id] = { kind: value.kind, name: value.name };
        }
      }
    }
    const name = typeof data.name === 'string' && data.name.trim() ? data.name.trim() : 'Imported flow';
    return {
      name: name.slice(0, 100),
      description: typeof data.description === 'string' ? data.description.trim().slice(0, 500) : '',
      definition: JSON.parse(JSON.stringify(definition)),
      connections: named,
    };
  }

  const flows = {
    list() {
      const data = request('flows.list');
      return [...data.flows, ...data.examples].map(summary);
    },
    get(id) {
      return request('flows.get', needID(id, 'flow'));
    },
    create(input) {
      const flow = typeof input === 'string' ? { name: input } : input;
      if (!isRecord(flow) || typeof flow.name !== 'string') throw new BotearError('Pass the new flow as { name, description?, definition? }.', 400, 'invalid');
      // Sin definición se crea con el flujo de partida, que no guarda descripción.
      if (flow.definition === undefined) {
        if (flow.description) throw new BotearError('A description can only be saved together with a definition. Pass { name, description, definition }, or leave out the description.', 400, 'invalid');
        return request('flows.create', null, { name: flow.name });
      }
      return request('flows.import', null, { name: flow.name, description: flow.description || '', definition: flow.definition }).flow;
    },
    save(id, changes) {
      needID(id, 'flow');
      if (!isRecord(changes)) throw new BotearError('Pass the changes as { name?, definition?, version? }.', 400, 'invalid');
      if (changes.version != null && !(Number.isSafeInteger(changes.version) && changes.version >= 0)) {
        throw new BotearError('version is the updatedAt of the flow you read, a whole number.', 400, 'invalid');
      }
      const current = flows.get(id);
      // Sin version se toma la del flujo que se acaba de leer: lo que falte sale de esa lectura.
      return request('flows.save', id, {
        name: changes.name === undefined ? current.name : changes.name,
        definition: changes.definition === undefined ? current.definition : changes.definition,
        version: changes.version == null ? current.updatedAt : changes.version,
      });
    },
    delete(id) {
      request('flows.delete', needID(id, 'flow'));
      return true;
    },
    duplicate(id) {
      return request('flows.duplicate', needID(id, 'flow'));
    },
    validate(flowOrDefinition) {
      return request('flows.validate', null, { definition: definitionOf(flowOrDefinition) }).issues;
    },
    simulate(flowOrDefinition, options) {
      const opts = isRecord(options) ? options : {};
      return request('flows.simulate', null, {
        definition: definitionOf(flowOrDefinition),
        state: isRecord(opts.state) ? opts.state : { nodeId: null },
        input: typeof opts.input === 'string' ? opts.input : '',
        apiMode: opts.apiMode || 'sample',
      });
    },
    chat(flowOrDefinition, messages, options) {
      const definition = definitionOf(flowOrDefinition);
      const opts = isRecord(options) ? options : {};
      const inputs = Array.isArray(messages) ? messages : [];
      const transcript = [];
      let state = { nodeId: null };
      let last = null;
      for (const input of [null, ...inputs]) {
        if (input !== null) transcript.push({ from: 'contact', text: String(input) });
        last = flows.simulate(definition, { state, input: input === null ? '' : String(input), apiMode: opts.apiMode });
        for (const text of last.replies) transcript.push({ from: 'bot', text });
        if (last.trace && last.trace.length) transcript.push({ from: 'trace', text: last.trace.join('\n') });
        state = last.state;
      }
      return { transcript, state, options: last.options, handoff: last.handoff };
    },
    export(id) {
      const flow = flows.get(id);
      const all = namedConnections();
      const used = {};
      for (const node of Object.values(flow.definition.nodes || {})) {
        const kind = connectionKind(node);
        if (!kind || !node.connectionId) continue;
        const found = all[kind].find((item) => item.id === node.connectionId);
        if (found) used[node.connectionId] = { kind, name: found.name };
      }
      return {
        format: FLOW_FILE_FORMAT,
        version: FLOW_FILE_VERSION,
        name: flow.name,
        description: flow.description,
        definition: flow.definition,
        connections: used,
      };
    },
    import(file, options) {
      const parsed = parseFlowFile(file);
      const opts = isRecord(options) ? options : {};
      const all = namedConnections();
      const sameName = (a, b) => a.trim().toLowerCase() === b.trim().toLowerCase();
      let missing = 0;
      for (const node of Object.values(parsed.definition.nodes)) {
        const kind = connectionKind(node);
        if (!kind) continue;
        const original = typeof node.connectionId === 'string' ? node.connectionId : '';
        const named = original ? parsed.connections[original] : undefined;
        const local =
          (named && named.kind === kind ? all[kind].find((item) => sameName(item.name, named.name)) : undefined) ||
          (!named ? all[kind].find((item) => item.id === original) : undefined);
        node.connectionId = local ? local.id : '';
        if (!local) missing++;
      }
      const name = typeof opts.name === 'string' && opts.name.trim() ? opts.name.trim() : parsed.name;
      const result = request('flows.import', null, { name, description: parsed.description, definition: parsed.definition });
      return { flow: summary(result.flow), stepsWithoutConnection: missing + (result.clearedConnections || 0) };
    },
  };

  // ---- Bots ----

  function cleanBot(bot) {
    if (isRecord(bot) && isRecord(bot.connection)) delete bot.connection.webhookToken;
    return bot;
  }

  const bots = {
    list() {
      return request('bots.list').bots.map(cleanBot);
    },
    get(id) {
      return cleanBot(request('bots.get', needID(id, 'bot')));
    },
    create(input) {
      if (!isRecord(input)) throw new BotearError('Pass the new bot as { name, flowId, service }.', 400, 'invalid');
      return cleanBot(request('bots.create', null, { name: input.name, flowId: input.flowId, service: input.service }));
    },
    update(id, changes) {
      needID(id, 'bot');
      if (!isRecord(changes)) throw new BotearError('Pass the changes as { name?, flowId? }.', 400, 'invalid');
      const current = bots.get(id);
      return cleanBot(request('bots.update', id, {
        name: changes.name === undefined ? current.name : changes.name,
        flowId: changes.flowId === undefined ? current.flowId : changes.flowId,
      }));
    },
    setStatus(id, status) {
      return cleanBot(request('bots.status', needID(id, 'bot'), { status }));
    },
    delete(id) {
      request('bots.delete', needID(id, 'bot'));
      return true;
    },
    services() {
      return request('services.list').services;
    },
  };

  // ---- Conexiones: solo lectura, salvo los endpoints de una API ----

  const cleanApi = (c) => ({
    id: c.id,
    name: c.name,
    baseUrl: c.baseUrl,
    endpoints: (c.endpoints || []).map((e) => ({ method: e.method, path: e.path, description: e.description })),
  });

  // La forma de una respuesta de ejemplo, con las reglas de frontend/src/lib/apiSchema.ts. Los
  // valores del ejemplo no se guardan.
  const UNKNOWN = { type: 'unknown' };
  const MAX_FIELDS = 100;

  function mergeSchemas(a, b) {
    if (a.type === 'null') return b;
    if (b.type === 'null') return a;
    if (a.type === 'object' && b.type === 'object') {
      const fields = a.fields.map(({ name, schema }) => {
        const other = b.fields.find((field) => field.name === name);
        return { name, schema: other ? mergeSchemas(schema, other.schema) : schema };
      });
      for (const field of b.fields) {
        if (fields.length < MAX_FIELDS && !fields.some((item) => item.name === field.name)) fields.push(field);
      }
      return { type: 'object', fields };
    }
    if (a.type === 'array' && b.type === 'array') return { type: 'array', items: mergeSchemas(a.items, b.items) };
    return a.type === b.type ? a : UNKNOWN;
  }

  function inferSchema(value, depth) {
    if (value === null) return { type: 'null' };
    if (depth >= 8) return UNKNOWN;
    if (Array.isArray(value)) {
      const items = value.slice(0, 20).map((item) => inferSchema(item, depth + 1));
      return { type: 'array', items: items.length ? items.reduce(mergeSchemas) : UNKNOWN };
    }
    if (typeof value === 'object') {
      return { type: 'object', fields: Object.entries(value).slice(0, MAX_FIELDS).map(([name, item]) => ({ name, schema: inferSchema(item, depth + 1) })) };
    }
    return ['string', 'number', 'boolean'].includes(typeof value) ? { type: typeof value } : UNKNOWN;
  }

  function inferResponse(example, label) {
    if (example === undefined || example === null || (typeof example === 'string' && !example.trim())) return null;
    try {
      return inferSchema(JSON.parse(typeof example === 'string' ? example : JSON.stringify(example)), 0);
    } catch (_) {
      throw new BotearError(`${label}: responseExample must be valid JSON.`, 400, 'invalid');
    }
  }

  const connections = {
    api() {
      return request('apiConnections.list').connections.map(cleanApi);
    },
    addEndpoints(connectionId, endpoints) {
      needID(connectionId, 'API connection');
      const added = Array.isArray(endpoints) ? endpoints : [endpoints];
      if (!added.length || !added.every((e) => isRecord(e) && typeof e.method === 'string' && typeof e.path === 'string')) {
        throw new BotearError('Pass the endpoints as [{ method, path, description?, responseExample? }].', 400, 'invalid');
      }
      for (let left = 2; ; left--) {
        const current = request('apiConnections.list').connections.find((c) => c.id === connectionId);
        if (!current) throw new BotearError('API connection not found.', 404, 'not_found');
        // El servicio guarda la lista entera: los que ya estaban van tal como llegaron.
        const all = (current.endpoints || []).slice();
        for (const e of added) {
          const method = e.method.trim().toUpperCase();
          const path = e.path.trim();
          const label = `${method} ${path}`;
          if (all.some((item) => item.method === method && item.path === path)) {
            throw new BotearError(`This connection already has ${label}. Nothing was saved.`, 409, 'conflict');
          }
          all.push({
            method,
            path,
            description: e.description === undefined || e.description === null ? '' : String(e.description),
            source: 'manual',
            addedBy: 'MCP',
            response: inferResponse(e.responseExample, label),
          });
        }
        try {
          return cleanApi(request('apiConnections.endpoints', connectionId, { endpoints: all, version: current.endpointsVersion }));
        } catch (error) {
          // Alguien cambió la lista mientras tanto: se vuelve a leer y se agregan a la nueva.
          if (error.status !== 409 || left === 0) throw error;
        }
      }
    },
    ai() {
      return request('aiConnections.list').connections.map((c) => ({ id: c.id, name: c.name, provider: c.provider, model: c.model }));
    },
  };

  const conversations = {
    list(options) {
      const opts = isRecord(options) ? options : {};
      const data = request('conversations.list');
      const byConversation = {};
      for (const m of data.messages) {
        (byConversation[m.conversationId] = byConversation[m.conversationId] || []).push({
          direction: m.direction,
          author: m.author,
          body: m.body,
          createdAt: m.createdAt,
        });
      }
      const limit = opts.messages === Infinity ? Infinity : Number.isFinite(opts.messages) ? Math.max(0, Math.floor(opts.messages)) : 20;
      return data.conversations
        .filter((c) => !opts.botId || c.botId === opts.botId)
        .map((c) => Object.assign({}, c, { messages: limit === 0 ? [] : (byConversation[c.id] || []).slice(-limit) }));
    },
  };

  const botear = Object.freeze({ flows, bots, connections, conversations });
  for (const part of [flows, bots, connections, conversations]) Object.freeze(part);
  Object.defineProperty(global, 'botear', { value: botear, enumerable: true });
  global.BotearError = BotearError;
  global.__json = (value) => {
    const text = JSON.stringify(value, null, 2);
    return text === undefined ? String(value) : text;
  };
})(this);
