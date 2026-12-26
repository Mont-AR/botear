// Herramientas del asistente de IA. Corren en el navegador con la misma API que usan las
// pantallas, así que el servidor aplica los mismos permisos que a la persona. El asistente no
// borra nada, no activa bots, no ve claves ni tokens, y pide el OK antes de cambiar algo activo.
import { api, ApiError, validateFlow } from '../api';
import { connectionFor } from '../aiTasks';
import { normalizeDefinition, placeNodes } from '../flow';
import { SERVICE_IDS, SERVICES } from '../services';
import type { ApiSchema, FlowDefinition, FlowNode, ServiceId, SimulationState, Snapshot } from '../types';

/** Lo que el asistente le muestra a la persona además del texto: un campo para la clave o un enlace. */
export type AssistantCard =
  | { kind: 'key'; connectionId: string; name: string; header: string }
  | { kind: 'link'; label: string; href: string };

export interface ToolContext {
  data: () => Snapshot;
  refresh: () => Promise<void>;
  /** Pide el OK de la persona en la barra. `false` si no lo da. */
  approve: (summary: string) => Promise<boolean>;
  /** La IA que hace el trabajo, para que se vea quién agregó cada cosa. */
  author?: string;
}

export interface ToolOutcome {
  /** Lo que lee el modelo. */
  content: string;
  isError?: boolean;
  card?: AssistantCard;
  /** Qué hizo, en pocas palabras, para la barra. */
  note: string;
}

export interface ToolSpec {
  name: string;
  description: string;
  parameters: Record<string, unknown>;
}

/** Lo más que lee el modelo de una herramienta, para que el chat no crezca de golpe. */
export const MAX_TOOL_RESULT = 20_000;
/** Un flujo va entero: con uno cortado, el modelo perdería pasos al guardarlo. */
const MAX_FLOW_RESULT = 100_000;

const str = (description: string) => ({ type: 'string', description });
const obj = (properties: Record<string, unknown>, required: string[] = []) => ({
  type: 'object',
  properties,
  required,
  additionalProperties: false,
});
const definitionSchema = {
  type: 'object',
  description: 'The flow: {"start": "<step id>", "nodes": {"<step id>": <step>}}. See the flow format in your instructions.',
  properties: { start: { type: 'string' }, nodes: { type: 'object' } },
  required: ['start', 'nodes'],
};

export const TOOLS: ToolSpec[] = [
  {
    name: 'get_overview',
    description:
      "Everything in the person's Botear: their flows, the read-only example flows, bots, API connections with their endpoints and the fields each endpoint returns, and AI connections. Keys are never shown. Call it first, and again when you need fresh ids.",
    parameters: obj({}),
  },
  {
    name: 'get_flow',
    description: 'One flow with its whole definition, without the editor positions, and its version. Pass that version to update_flow.',
    parameters: obj({ flowId: str('The flow id.') }, ['flowId']),
  },
  {
    name: 'create_flow',
    description:
      'Creates and saves a new flow. It is checked first: if it has problems, nothing is saved and you get the problems to fix. Positions are added for you.',
    parameters: obj({ name: str('Short name for the flow.'), definition: definitionSchema }, ['name', 'definition']),
  },
  {
    name: 'update_flow',
    description:
      "Saves changes to one of the person's flows: send the whole definition, and keep the id of every step you keep. Send the version that get_flow (or your last create_flow or update_flow) returned: if the person changed the flow since then, nothing is saved and you read it again. Examples are read-only: create a new flow instead. If an active bot uses the flow, the person is asked to allow the change first.",
    parameters: obj(
      { flowId: str('The flow id.'), version: { type: 'number', description: 'The version you read.' }, name: str('New name, if it changes.'), definition: definitionSchema },
      ['flowId', 'version', 'definition'],
    ),
  },
  {
    name: 'test_flow',
    description:
      "Runs a test conversation with a saved flow, like the editor's test chat: the greeting, then one turn per message. It never calls external APIs: API steps use their sample response (apiMode sample), an empty list (empty) or a failure (error). AI steps do call the real model, and the provider charges each answer.",
    parameters: obj(
      {
        flowId: str('The flow id.'),
        messages: { type: 'array', items: { type: 'string' }, description: 'What the contact writes, in order. Up to 12.' },
        apiMode: { type: 'string', enum: ['sample', 'empty', 'error'] },
      },
      ['flowId', 'messages'],
    ),
  },
  {
    name: 'connect_api',
    description:
      "Adds a connection to an external API by its base URL, for API steps. Never ask for the key in the chat: if the API needs one, pass authHeader (for example Authorization or X-API-Key) and the person types the key in a field that the chat shows them, which you never see. Then find its endpoints with find_api_endpoints.",
    parameters: obj(
      {
        name: str('Short name, for example the business system it connects to.'),
        baseUrl: str('The base URL, for example https://api.example.com/v1.'),
        authHeader: str('Header that carries the key, or empty if the API needs no key.'),
      },
      ['name', 'baseUrl'],
    ),
  },
  {
    name: 'find_api_endpoints',
    description:
      'Looks for the OpenAPI document of an API connection (at the given URL, or at the base URL and the usual places) and saves the GET and POST endpoints it describes. It replaces endpoints detected before and keeps the ones added by hand.',
    parameters: obj({ connectionId: str('The API connection id.'), url: str("URL of the OpenAPI document, if you know it. It must be on the connection's server.") }, ['connectionId']),
  },
  {
    name: 'add_api_endpoint',
    description: 'Adds one endpoint to an API connection by hand, when there is no OpenAPI document.',
    parameters: obj(
      {
        connectionId: str('The API connection id.'),
        method: { type: 'string', enum: ['GET', 'POST'] },
        path: str('Path relative to the base URL, starting with /.'),
        description: str('What it does.'),
        responseExample: str('An example JSON answer, so flows know its fields. Optional.'),
      },
      ['connectionId', 'method', 'path', 'description'],
    ),
  },
  {
    name: 'create_bot',
    description:
      'Creates a bot that answers with one of the flows. It starts without a channel: the person connects it themselves in the bot settings (the channel token is never typed in this chat).',
    parameters: obj(
      { name: str('Bot name.'), flowId: str('The flow it uses.'), service: { type: 'string', enum: SERVICE_IDS } },
      ['name', 'flowId', 'service'],
    ),
  },
  {
    name: 'update_bot',
    description: "Renames a bot or changes its flow. Changing the flow of an active bot asks the person to allow it first; a rename doesn't.",
    parameters: obj({ botId: str('The bot id.'), name: str('New name.'), flowId: str('New flow id.') }, ['botId']),
  },
];

type Input = Record<string, unknown>;

class ToolInputError extends Error {}

function text(input: Input, key: string, required = true): string {
  const value = input[key];
  if (value === undefined || value === null || value === '') {
    if (required) throw new ToolInputError(`"${key}" is required.`);
    return '';
  }
  if (typeof value !== 'string') throw new ToolInputError(`"${key}" must be text.`);
  return value.trim();
}

/** Lo que manda el modelo pasa a ser un flujo que entienden el editor y el motor. */
function readDefinition(input: Input, previous?: FlowDefinition | null): FlowDefinition {
  const raw = input.definition;
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) throw new ToolInputError('"definition" must be an object with start and nodes.');
  const { start, nodes } = raw as { start?: unknown; nodes?: unknown };
  if (typeof start !== 'string' || !nodes || typeof nodes !== 'object' || Array.isArray(nodes)) {
    throw new ToolInputError('"definition" needs "start" (a step id) and "nodes" (the steps by id).');
  }
  for (const [id, node] of Object.entries(nodes)) {
    if (!node || typeof node !== 'object' || Array.isArray(node)) throw new ToolInputError(`Step "${id}" must be an object.`);
  }
  const goodOption = (option: unknown) => {
    if (!option || typeof option !== 'object' || Array.isArray(option)) return false;
    const { label, next } = option as { label?: unknown; next?: unknown };
    return (label == null || typeof label === 'string') && (next == null || typeof next === 'string');
  };
  for (const [id, node] of Object.entries(nodes as Record<string, { kind?: unknown; options?: unknown }>)) {
    const { options } = node;
    // Una vuelta al inicio no tiene opciones: normalizeDefinition descarta las que traiga.
    if (options == null || node.kind === 'goto') continue;
    if (!Array.isArray(options) || !options.every(goodOption)) {
      throw new ToolInputError(`Step "${id}": "options" must be a list of {"label": text, "next": step id or null}.`);
    }
  }
  // Primero se completan los campos que faltan (un paso sin options, por ejemplo); las
  // posiciones que no sirven se sacan para que placeNodes las ubique.
  const normalized = normalizeDefinition({ start, nodes: nodes as Record<string, FlowNode> });
  const cleaned: Record<string, FlowNode> = {};
  for (const [id, node] of Object.entries(normalized.nodes)) {
    const original = (nodes as Record<string, { position?: unknown }>)[id].position as { x?: unknown; y?: unknown } | undefined;
    const valid = !!original && typeof original === 'object' && Number.isFinite(original.x) && Number.isFinite(original.y);
    cleaned[id] = valid ? node : ({ ...node, position: undefined } as unknown as FlowNode);
  }
  return placeNodes({ start, nodes: cleaned }, previous);
}

function sameServer(url: string, baseUrl: string): boolean {
  try {
    const a = new URL(url);
    const b = new URL(baseUrl);
    return a.protocol === b.protocol && a.host.toLowerCase() === b.host.toLowerCase();
  } catch {
    return false;
  }
}

/** El flujo como lo lee el modelo: sin las posiciones del editor. */
function withoutPositions(definition: FlowDefinition) {
  const nodes: Record<string, unknown> = {};
  for (const [id, { position: _position, ...node }] of Object.entries(definition.nodes)) nodes[id] = node;
  return { start: definition.start, nodes };
}

/** Los campos que devuelve un endpoint, como rutas: `items[].name`. */
export function schemaFields(schema: ApiSchema | null, limit = 40): string[] {
  const out: string[] = [];
  const walk = (node: ApiSchema, path: string) => {
    if (out.length >= limit) return;
    if (node.type === 'object') {
      if (node.fields.length === 0 && path) out.push(path);
      for (const field of node.fields) walk(field.schema, path ? `${path}.${field.name}` : field.name);
    } else if (node.type === 'array') {
      walk(node.items, `${path || ''}[]`);
    } else if (path) {
      out.push(`${path} (${node.type})`);
    }
  };
  if (schema) walk(schema, '');
  return out;
}

function overview(data: Snapshot) {
  const usedBy = (flowId: string) => data.bots.filter((bot) => bot.flowId === flowId).map((bot) => ({ id: bot.id, name: bot.name, status: bot.status }));
  const replies = connectionFor(data, 'replies')?.id;
  return {
    flows: data.flows.map((flow) => ({
      id: flow.id,
      version: flow.updatedAt,
      name: flow.name,
      description: flow.description,
      steps: Object.keys(flow.definition.nodes).length,
      usedByBots: usedBy(flow.id),
    })),
    exampleFlows: data.examples.map((flow) => ({ id: flow.id, name: flow.name, description: flow.description })),
    bots: data.bots.map((bot) => ({
      id: bot.id,
      name: bot.name,
      service: bot.service,
      flowId: bot.flowId,
      status: bot.status,
      channel: bot.connection.status === 'connected' ? 'connected' : 'not connected yet',
    })),
    apiConnections: data.apiConnections.map((connection) => ({
      id: connection.id,
      name: connection.name,
      baseUrl: connection.baseUrl,
      key: connection.authHeader ? (connection.secretSet ? `set, sent in ${connection.authHeader}` : `missing: the person still has to enter it`) : 'not needed',
      endpoints: connection.endpoints.map((endpoint) => ({
        method: endpoint.method,
        path: endpoint.path,
        description: endpoint.description,
        returns: schemaFields(endpoint.response),
      })),
    })),
    aiConnections: data.aiConnections.map((connection) => ({ id: connection.id, name: connection.name, provider: connection.provider, model: connection.model, useForAiSteps: connection.id === replies })),
    channels: SERVICE_IDS.map((id) => ({ id, name: SERVICES[id].label })),
  };
}

function problems(definition: FlowDefinition): string | null {
  const issues = validateFlow(definition);
  if (issues.length === 0) return null;
  return JSON.stringify({
    saved: false,
    problems: issues.map((issue) => (issue.nodeId ? `Step "${issue.nodeId}": ${issue.message}` : issue.message)),
  });
}

function findFlow(data: Snapshot, flowId: string) {
  const flow = [...data.flows, ...data.examples].find((item) => item.id === flowId);
  if (!flow) throw new ToolInputError(`There is no flow with id "${flowId}". Call get_overview for the ids.`);
  return flow;
}

const result = (value: unknown, note: string, card?: AssistantCard): ToolOutcome => ({ content: JSON.stringify(value), note, card });

/** Corre una herramienta. Nunca lanza: un error vuelve como resultado para que el modelo lo corrija. */
export async function runTool(name: string, input: Input, ctx: ToolContext): Promise<ToolOutcome> {
  try {
    const outcome = await run(name, input, ctx);
    if (name === 'get_flow' && !outcome.isError) {
      if (outcome.content.length <= MAX_FLOW_RESULT) return outcome;
      return {
        content: "This flow is too long to read here, so you can't change it. Tell the person to edit it in the flow editor.",
        isError: true,
        note: outcome.note,
      };
    }
    if (outcome.content.length > MAX_TOOL_RESULT) {
      outcome.content = `${outcome.content.slice(0, MAX_TOOL_RESULT)}… (cut: the result was too long)`;
    }
    return outcome;
  } catch (error) {
    const message =
      error instanceof ToolInputError || error instanceof ApiError
        ? error.message
        : 'Something went wrong while running this step.';
    return { content: message, isError: true, note: 'Could not finish a step' };
  }
}

async function run(name: string, input: Input, ctx: ToolContext): Promise<ToolOutcome> {
  switch (name) {
    case 'get_overview':
      await ctx.refresh();
      return result(overview(ctx.data()), 'Looked at your Botear');

    case 'get_flow': {
      await ctx.refresh();
      const flow = findFlow(ctx.data(), text(input, 'flowId'));
      const usedByBots = ctx.data().bots.filter((bot) => bot.flowId === flow.id).map((bot) => ({ id: bot.id, name: bot.name, status: bot.status }));
      return result(
        { id: flow.id, version: flow.updatedAt, name: flow.name, description: flow.description, isExample: flow.isExample, usedByBots, definition: withoutPositions(flow.definition) },
        `Read the flow “${flow.name}”`,
      );
    }

    case 'create_flow': {
      const flowName = text(input, 'name');
      const definition = readDefinition(input);
      const issues = problems(definition);
      if (issues) return { content: issues, isError: true, note: 'Checked a flow draft' };
      const created = await api.createFlow(flowName);
      let saved;
      try {
        saved = await api.saveFlow(created.id, { name: flowName, definition, version: created.updatedAt });
      } catch (error) {
        // El flujo vacío que se creó recién no sirve: se borra.
        await api.deleteFlow(created.id).catch(() => undefined);
        throw error;
      }
      // Ya se guardó: un error al refrescar no lo convierte en fallo.
      await ctx.refresh().catch(() => undefined);
      return result({ saved: true, flowId: created.id, version: saved.updatedAt }, `Created the flow “${flowName}”`, {
        kind: 'link',
        label: `Open “${flowName}”`,
        href: `#/flows/${encodeURIComponent(created.id)}`,
      });
    }

    case 'update_flow': {
      await ctx.refresh();
      const data = ctx.data();
      const flow = findFlow(data, text(input, 'flowId'));
      if (flow.isExample) throw new ToolInputError('Examples are read-only. Create a new flow with create_flow instead.');
      if (input.version !== flow.updatedAt) {
        return { content: `The flow changed since you read it, or the version is missing. Nothing was saved. Call get_flow and make your change on the current version.`, isError: true, note: 'Read the flow again' };
      }
      const flowName = text(input, 'name', false) || flow.name;
      const definition = readDefinition(input, flow.definition);
      const issues = problems(definition);
      if (issues) return { content: issues, isError: true, note: 'Checked a flow draft' };
      const active = data.bots.filter((bot) => bot.flowId === flow.id && bot.status === 'active');
      if (active.length > 0) {
        const names = active.map((bot) => `“${bot.name}”`).join(', ');
        const allowed = await ctx.approve(`Save changes to the flow “${flow.name}”? ${names} ${active.length === 1 ? 'uses it and is' : 'use it and are'} active, so contacts get the new version right away.`);
        if (!allowed) return { content: "The person didn't allow this change. Nothing was saved.", isError: true, note: 'Change not allowed' };
        // Mientras esperaba el OK, la persona pudo cambiar el flujo: no se pisan sus cambios.
        await ctx.refresh();
        const now = ctx.data().flows.find((item) => item.id === flow.id);
        if (!now || now.updatedAt !== flow.updatedAt) {
          return { content: 'The flow changed while you waited for the OK. Nothing was saved. Call get_flow and make your change on the new version.', isError: true, note: 'The flow changed meanwhile' };
        }
      }
      let saved;
      try {
        // Con la versión que se leyó: si alguien guardó mientras tanto, no se pisa.
        saved = await api.saveFlow(flow.id, { name: flowName, definition, version: flow.updatedAt });
      } catch (error) {
        if (error instanceof ApiError && error.code === 'conflict') {
          // Así el editor abierto se entera de la versión nueva.
          await ctx.refresh().catch(() => undefined);
          return { content: 'The flow changed while you worked on it. Nothing was saved. Call get_flow and make your change on the new version.', isError: true, note: 'The flow changed meanwhile' };
        }
        throw error;
      }
      await ctx.refresh().catch(() => undefined);
      return result({ saved: true, flowId: flow.id, version: saved.updatedAt }, `Saved the flow “${flowName}”`, {
        kind: 'link',
        label: `Open “${flowName}”`,
        href: `#/flows/${encodeURIComponent(flow.id)}`,
      });
    }

    case 'test_flow': {
      await ctx.refresh();
      const flow = findFlow(ctx.data(), text(input, 'flowId'));
      const messages = input.messages;
      if (!Array.isArray(messages) || messages.length > 12 || messages.some((m) => typeof m !== 'string')) {
        throw new ToolInputError('"messages" must be a list of up to 12 texts.');
      }
      const apiMode = (['sample', 'empty', 'error'] as const).find((mode) => mode === input.apiMode) ?? 'sample';
      const transcript: { from: 'bot' | 'contact' | 'trace'; text: string }[] = [];
      let state: SimulationState = { nodeId: null };
      let handoff = false;
      let options: string[] = [];
      for (const message of [null, ...(messages as string[])]) {
        if (message !== null) transcript.push({ from: 'contact', text: message });
        const step = await api.simulate(flow.definition, state, message ?? '', apiMode);
        for (const line of step.trace) transcript.push({ from: 'trace', text: line });
        for (const reply of step.replies) transcript.push({ from: 'bot', text: reply });
        state = step.state;
        options = step.options;
        handoff = handoff || step.handoff;
      }
      return result({ transcript, options, handoff, endedAt: state.nodeId }, `Tested the flow “${flow.name}”`);
    }

    case 'connect_api': {
      const connectionName = text(input, 'name');
      const baseUrl = text(input, 'baseUrl');
      const authHeader = text(input, 'authHeader', false);
      if (authHeader && !/^[A-Za-z0-9-]{1,64}$/.test(authHeader)) {
        throw new ToolInputError('"authHeader" can only have letters, numbers, and hyphens.');
      }
      // La conexión queda con su cabecera y sin clave: la persona la escribe en la tarjeta.
      const created = await api.saveApiConnection(null, { name: connectionName, baseUrl, authHeader, secret: '' });
      await ctx.refresh();
      const card: AssistantCard | undefined = authHeader
        ? { kind: 'key', connectionId: created.id, name: connectionName, header: authHeader }
        : undefined;
      return result(
        {
          connectionId: created.id,
          key: authHeader
            ? 'The person now sees a field to type the key. You never see it. Go on; find_api_endpoints works without the key on most APIs.'
            : 'not needed',
        },
        `Connected the API “${connectionName}”`,
        card,
      );
    }

    case 'find_api_endpoints': {
      const connectionId = text(input, 'connectionId');
      await ctx.refresh();
      const connection = ctx.data().apiConnections.find((item) => item.id === connectionId);
      if (!connection) throw new ToolInputError(`There is no API connection with id "${connectionId}".`);
      const url = text(input, 'url', false) || connection.baseUrl;
      // Solo en el servidor de la conexión: lo que lee el modelo no puede mandarlo a buscar a otro lado.
      if (!sameServer(url, connection.baseUrl)) {
        throw new ToolInputError(`The URL must be on the connection's server (${new URL(connection.baseUrl).host}).`);
      }
      const found = await api.detectApiEndpoints(connectionId, { url }, ctx.author);
      await ctx.refresh();
      const updated = ctx.data().apiConnections.find((item) => item.id === connectionId);
      return result(
        {
          detected: found.detected,
          skipped: found.skipped,
          documentUrl: found.url,
          endpoints: (updated?.endpoints ?? []).map((endpoint) => ({
            method: endpoint.method,
            path: endpoint.path,
            description: endpoint.description,
            returns: schemaFields(endpoint.response),
          })),
        },
        `Found ${found.detected} ${found.detected === 1 ? 'endpoint' : 'endpoints'} in “${connection.name}”`,
      );
    }

    case 'add_api_endpoint': {
      const connectionId = text(input, 'connectionId');
      const method = input.method === 'POST' ? 'POST' : input.method === 'GET' ? 'GET' : null;
      if (!method) throw new ToolInputError('"method" must be GET or POST.');
      await api.saveApiEndpoint(connectionId, null, {
        method,
        path: text(input, 'path'),
        description: text(input, 'description', false),
        responseExample: text(input, 'responseExample', false),
        addedBy: ctx.author,
      });
      await ctx.refresh();
      return result({ saved: true }, `Added ${method} ${text(input, 'path')}`);
    }

    case 'create_bot': {
      const service = SERVICE_IDS.find((id) => id === input.service) as ServiceId | undefined;
      if (!service) throw new ToolInputError(`"service" must be one of: ${SERVICE_IDS.join(', ')}.`);
      await ctx.refresh();
      const flow = findFlow(ctx.data(), text(input, 'flowId'));
      const botName = text(input, 'name');
      const bot = await api.createBot({ name: botName, flowId: flow.id, service });
      await ctx.refresh();
      return result(
        { botId: bot.id, status: bot.status, next: `The person connects it to ${SERVICES[service].label} in the bot settings.` },
        `Created the bot “${botName}”`,
        { kind: 'link', label: `Connect “${botName}” to ${SERVICES[service].shortLabel}`, href: `#/bots/${encodeURIComponent(bot.id)}/settings` },
      );
    }

    case 'update_bot': {
      await ctx.refresh();
      const data = ctx.data();
      const bot = data.bots.find((item) => item.id === text(input, 'botId'));
      if (!bot) throw new ToolInputError(`There is no bot with id "${text(input, 'botId')}".`);
      const flowId = text(input, 'flowId', false) || bot.flowId;
      if (flowId !== bot.flowId) findFlow(data, flowId);
      const botName = text(input, 'name', false) || bot.name;
      if (bot.status === 'active' && flowId !== bot.flowId) {
        const flowName = [...data.flows, ...data.examples].find((flow) => flow.id === flowId)?.name ?? flowId;
        const allowed = await ctx.approve(`Change the flow of “${bot.name}” to “${flowName}”? The bot is active, so contacts get the new flow right away.`);
        if (!allowed) return { content: "The person didn't allow this change. Nothing was saved.", isError: true, note: 'Change not allowed' };
        // Mientras esperaba el OK, la persona pudo cambiar el bot: no se pisan sus cambios.
        await ctx.refresh();
        const now = ctx.data().bots.find((item) => item.id === bot.id);
        if (!now || now.name !== bot.name || now.flowId !== bot.flowId || now.status !== bot.status) {
          return { content: 'The bot changed while you waited for the OK. Nothing was saved. Call get_overview and try again if it still makes sense.', isError: true, note: 'The bot changed meanwhile' };
        }
      }
      await api.updateBot(bot.id, { name: botName, flowId });
      await ctx.refresh();
      return result({ saved: true }, `Updated the bot “${botName}”`);
    }
  }
  throw new ToolInputError(`There is no tool called "${name}".`);
}
