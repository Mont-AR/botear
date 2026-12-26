// Backend simulado. Aplica las mismas reglas que los servicios, incluidos los permisos, y guarda
// los datos en el navegador. Las personas y los roles los pone cada edición (`$edition/demo`).
import type {
  AiConnection,
  AiConnectionInput,
  AiModel,
  AiModelsInput,
  AssistantMessage,
  AssistantTurn,
  AiProviderId,
  AiTask,
  AiTasks,
  ApiConnection,
  ApiEndpoint,
  ApiTestMode,
  ApiToken,
  Bot,
  BotConnection,
  Conversation,
  Flow,
  FlowAssistantMessage,
  FlowAssistantResult,
  FlowDefinition,
  Message,
  MessageTemplate,
  Organization,
  Permission,
  ServiceId,
  Snapshot,
  SimulationResult,
  SimulationState,
  TemplateContent,
} from '../types';
import { withDetectedEndpoints, withEndpoint, withoutEndpoint, type DetectResult, type OpenApiSource } from '../apiEndpoints';
import { roleCanOnBot, roleHas } from '../permissions';
import { SERVICES, templateAccount } from '../services';
import { templateVariables, validateTemplateContent, validateTemplateName } from '../templates';
import { AI_PROVIDERS, OWNER_ROLE } from '../types';
import { checkOptions } from '../aiOptions';
import { NO_TASKS } from '../aiTasks';
import { stepFlow, validateFlow } from './engine';
import type { FlowImport } from '../flowFile';
import { normalizeDefinition } from '../flow';
import { DEMO_ID } from '$edition/demo';
import { createSeed, DEMO_API_HOST, DEMO_OPENAPI, type MockDb } from './seed';

const STORAGE_KEY = `botear-demo-v14-${DEMO_ID}`;

import { ApiError, FLOW_CHANGED } from '../errors';

export { ApiError };

function load(): MockDb {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) return JSON.parse(raw) as MockDb;
  } catch {
    // Sin acceso al almacenamiento, la demo funciona solo en memoria.
  }
  return createSeed();
}

let db: MockDb = load();

/** Los datos de la demo, para lo que agrega cada edición. Después de cambiarlos va `persist`. */
export const mockDb = (): MockDb => db;

export function persist(): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(db));
  } catch {
    // Ver `load`.
  }
}

let counter = 0;
let tokens: (ApiToken & { value: string; userId: string })[] = [];
export const newId = (prefix: string) => `${prefix}-${Date.now().toString(36)}${(counter++).toString(36)}`;

function find<T>(item: T | undefined, what: string): T {
  if (!item) throw new ApiError('not_found', `Couldn't find ${what}.`);
  return item;
}

const getBot = (id: string) => find(db.bots.find((bot) => bot.id === id), 'the bot');
const getFlow = (id: string) => find(db.flows.find((flow) => flow.id === id), 'the flow');
const getConversation = (id: string) =>
  find(db.conversations.find((conversation) => conversation.id === id), 'the conversation');
const getTemplate = (id: string) => find(db.templates.find((template) => template.id === id), 'the template');
const getAiConnection = (id: string) => find(db.aiConnections.find((item) => item.id === id), 'the AI connection');
const getApiConnection = (id: string) => find(db.apiConnections.find((item) => item.id === id), 'the API connection');
export const getUser = (id: string) => find(db.users.find((user) => user.id === id), 'the user');

/** Los permisos de un usuario salen siempre de su rol. */
function hasPermission(userId: string, permission: Permission): boolean {
  return roleHas(db.roles, getUser(userId).role, permission);
}

const canOnBot = (userId: string, permission: Permission, botId: string) =>
  roleCanOnBot(db.roles, getUser(userId).role, permission, botId);

function requirePermission(userId: string, permission: Permission): void {
  if (!hasPermission(userId, permission)) {
    throw new ApiError('forbidden', "You don't have permission to do this.");
  }
}

/** Los permisos de conversaciones se definen por cada bot. */
function requireOnBot(userId: string, permission: Permission, botId: string): void {
  if (!canOnBot(userId, permission, botId)) {
    throw new ApiError('forbidden', "You don't have permission to do this on this bot.");
  }
}

export function requireOwner(userId: string): void {
  if (getUser(userId).role !== OWNER_ROLE) {
    throw new ApiError('forbidden', 'Only the organization owner can do this.');
  }
}

/** Un token para el webhook. `getRandomValues` también existe fuera de HTTPS, a diferencia de `randomUUID`. */
function newWebhookToken(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(24));
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

/** Lo devuelve sin datos que no sean de la definición del template. */
function cleanTemplateContent(content: TemplateContent): TemplateContent {
  const clean: TemplateContent = {
    category: content.category,
    header: content.header.trim(),
    body: content.body.trim(),
    footer: content.footer.trim(),
    samples: {},
    buttons: content.buttons.map((button) => ({
      type: button.type,
      text: button.text.trim(),
      ...(button.type === 'url' ? { url: button.url?.trim() ?? '' } : {}),
    })),
  };
  for (const number of templateVariables(clean)) clean.samples[number] = content.samples[number]?.trim() ?? '';
  const issues = validateTemplateContent(clean);
  if (issues.length > 0) throw new ApiError('invalid', issues[0]);
  return clean;
}

/** Los templates los tiene el servicio, y sin cuenta cargada no hay dónde guardarlos. */
function requireTemplateAccount(bot: Bot): string {
  if (!SERVICES[bot.service].templates) throw new ApiError('invalid', "This bot's service doesn't use templates.");
  const account = templateAccount(bot);
  if (!account) throw new ApiError('invalid', 'Complete the connection first.');
  return account;
}

function apiConnectionInput(input: { name: string; baseUrl: string; authHeader: string; secret: string }, hadSecret: boolean) {
  const name = input.name.trim();
  const baseUrl = input.baseUrl.trim().replace(/\/+$/, '');
  const authHeader = input.authHeader.trim();
  if (!name) throw new ApiError('invalid', 'The connection needs a name.');
  let url: URL;
  try {
    url = new URL(baseUrl);
  } catch {
    throw new ApiError('invalid', 'Enter a valid URL.');
  }
  const local = url.hostname === 'localhost' || url.hostname === '127.0.0.1';
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && local)) {
    throw new ApiError('invalid', 'The URL must use https://.');
  }
  if (url.search || url.hash || url.username || url.password) {
    throw new ApiError('invalid', 'Keep the URL to the server and base path. Keys go in the secret.');
  }
  if (authHeader && !/^[A-Za-z0-9-]+$/.test(authHeader)) {
    throw new ApiError('invalid', 'The header name can only have letters, numbers, and hyphens.');
  }
  const hasSecret = hadSecret || !!input.secret.trim();
  if (!authHeader && input.secret.trim()) throw new ApiError('invalid', 'Enter the header that carries the secret.');
  return { name, baseUrl, authHeader, secretSet: !!authHeader && hasSecret };
}

/** Mismas reglas que el servicio ai, salvo la revisión de direcciones, que hace el servidor. */
/** Otro proveedor u otra URL no recibe la clave guardada: hay que cargarla de nuevo. */
function aiConnectionValues(existing: AiConnection | null, input: AiConnectionInput): Omit<AiConnection, 'id'> {
  const values = aiConnectionInput(input, !!existing?.secretSet);
  if (existing?.secretSet && !input.secret.trim() && (existing.baseUrl !== values.baseUrl || existing.provider !== values.provider)) {
    throw new ApiError('invalid', 'Enter the API key again to use it with the new provider or URL.');
  }
  return values;
}

function aiConnectionInput(input: AiConnectionInput, hadSecret: boolean): Omit<AiConnection, 'id'> {
  const name = input.name.trim();
  const model = input.model.trim();
  const secret = input.secret.trim();
  const provider = AI_PROVIDERS.find((item) => item.id === input.provider);
  if (!name) throw new ApiError('invalid', 'The connection needs a name.');
  if (!provider) throw new ApiError('invalid', 'Choose a provider.');
  if (!model) throw new ApiError('invalid', 'Enter the model name.');
  if (!/^[\x21-\x7E]+$/.test(model)) throw new ApiError('invalid', 'Enter the model name exactly as your provider shows it, without spaces.');
  if (provider.keyRequired && !secret && !hadSecret) throw new ApiError('invalid', 'Enter the API key.');
  const baseUrl = input.baseUrl.trim().replace(/\/+$/, '') || provider.defaultUrl;
  if (!baseUrl) throw new ApiError('invalid', 'Enter the URL of the LM Studio server, for example http://host.docker.internal:1234/v1.');
  let url: URL;
  try {
    url = new URL(baseUrl);
  } catch {
    throw new ApiError('invalid', 'Enter a valid URL.');
  }
  const local = ['localhost', '127.0.0.1', 'host.docker.internal'].includes(url.hostname);
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && local)) {
    throw new ApiError('invalid', 'The URL must use https://.');
  }
  if (url.search || url.hash || url.username || url.password) {
    throw new ApiError('invalid', 'Keep the URL to the server and base path. The key goes in its own field.');
  }
  const maxTokens = input.maxTokens || 0;
  const thinking = input.thinking || '';
  const effort = input.effort || '';
  const problem = checkOptions(provider.id, model, maxTokens, thinking, effort);
  if (problem) throw new ApiError('invalid', problem);
  return { name, provider: provider.id, model, baseUrl, secretSet: !!secret || hadSecret, maxTokens, thinking, effort };
}

/** Modelos que la demo muestra sin llamar a nadie: los de Claude y DeepSeek, con lo que admite cada uno. */
const DEMO_MODELS: Partial<Record<AiProviderId, AiModel[]>> = {
  anthropic: [
    { id: 'claude-opus-5-5', name: 'Claude Opus 5.5', maxTokens: 128000, thinking: ['adaptive'], efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
    { id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5', maxTokens: 128000, thinking: ['adaptive', 'off'], efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
    { id: 'claude-haiku-5-5', name: 'Claude Haiku 5.5', maxTokens: 128000, thinking: ['adaptive', 'off'], efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
  ],
  deepseek: [
    { id: 'deepseek-chat', name: 'deepseek-chat', thinking: [], efforts: [] },
    { id: 'deepseek-reasoner', name: 'deepseek-reasoner', thinking: [], efforts: [] },
  ],
};

function assertValid(definition: FlowDefinition): void {
  const issues = validateFlow(definition);
  if (issues.length > 0) {
    throw new ApiError('invalid', `This flow has ${issues.length} issue(s) to fix.`);
  }
}

/** Un bot queda listo para probar cuando tiene todos los datos obligatorios. */
function connectionStatus(service: ServiceId, connection: Pick<BotConnection, 'values' | 'secretsSet'>): BotConnection['status'] {
  const complete = SERVICES[service].fields
    .filter((field) => field.required)
    .every((field) => (field.secret ? connection.secretsSet.includes(field.id) : !!connection.values[field.id]));
  return complete ? 'untested' : 'not_configured';
}

/** Los tokens se van con la persona. */
export function dropTokens(userId: string): void {
  tokens = tokens.filter((item) => item.userId !== userId);
}

export const backend = {
  reset(): void {
    db = createSeed();
    tokens = [];
    persist();
  },

  snapshot(userId: string): Snapshot {
    const user = getUser(userId);
    const can = (permission: Permission) => hasPermission(userId, permission);
    const ownFlows = db.flows.filter((flow) => !flow.isExample);
    const canSeeBots = can('bots.view');
    // Quien solo ve las conversaciones de un bot no recibe sus datos de conexión.
    const bots = db.bots
      .filter((bot) => canSeeBots || canOnBot(userId, 'conversations.view', bot.id))
      .map((bot) =>
        canSeeBots
          ? bot
          : { ...bot, connection: { values: {}, secretsSet: [], status: bot.connection.status, address: null, webhookToken: '' } },
      );
    const conversations = db.conversations.filter((item) => canOnBot(userId, 'conversations.view', item.botId));
    const conversationIds = conversations.map((item) => item.id);
    return {
      user,
      organization: db.organization,
      roles: db.roles,
      members: db.users,
      examples: db.flows.filter((flow) => flow.isExample),
      flows: can('flows.view') ? ownFlows : [],
      flowOptions: canSeeBots ? ownFlows.map(({ id, name }) => ({ id, name })) : [],
      bots,
      conversations,
      messages: db.messages.filter((message) => conversationIds.includes(message.conversationId)),
      apiConnections: can('flows.view') ? db.apiConnections : [],
      aiConnections: can('flows.view') ? db.aiConnections : [],
      aiTasks: can('flows.view') ? { ...db.aiTasks } : { ...NO_TASKS },
      templates: canSeeBots ? db.templates : [],
    };
  },

  updateOrganization(userId: string, changes: Organization): void {
    requireOwner(userId);
    if (!changes.name.trim()) throw new ApiError('invalid', 'Enter a name.');
    db.organization = { name: changes.name.trim(), timeZone: changes.timeZone };
    persist();
  },

  createFlow(userId: string, name: string): Flow {
    requirePermission(userId, 'flows.create');
    if (!name.trim()) throw new ApiError('invalid', 'The flow needs a name.');
    const flow: Flow = {
      id: newId('f'),
      isExample: false,
      name: name.trim(),
      description: '',
      createdBy: userId,
      updatedAt: Date.now(),
      definition: {
        start: 'start',
        nodes: {
          start: {
            message: 'Hi! How can we help you?',
            position: { x: 0, y: 40 },
            options: [{ label: 'I want more information', next: 'reply' }],
          },
          reply: {
            message: "Tell us what you need and we'll answer here.",
            position: { x: 340, y: 40 },
            options: [],
          },
        },
      },
    };
    db.flows.push(flow);
    persist();
    return flow;
  },

  saveFlow(userId: string, flowId: string, changes: { name: string; definition: FlowDefinition; version?: number }): Flow {
    const flow = getFlow(flowId);
    if (flow.isExample) throw new ApiError('forbidden', 'Example flows are read-only.');
    requirePermission(userId, 'flows.edit');
    if (!changes.name.trim()) throw new ApiError('invalid', 'The flow needs a name.');
    assertValid(changes.definition);
    for (const node of Object.values(changes.definition.nodes)) {
      if (node.kind === 'api') getApiConnection(node.connectionId);
    }
    // Como el servicio: la versión se compara después de validar, justo antes de guardar.
    if (changes.version !== undefined && changes.version !== flow.updatedAt) {
      throw new ApiError('conflict', FLOW_CHANGED);
    }
    flow.name = changes.name.trim();
    flow.definition = changes.definition;
    // Igual que el servicio: la versión sube siempre, aunque dos guardados caigan en el mismo milisegundo.
    flow.updatedAt = Math.max(Date.now(), flow.updatedAt + 1);
    persist();
    return flow;
  },

  duplicateFlow(userId: string, flowId: string): Flow {
    requirePermission(userId, 'flows.create');
    const source = getFlow(flowId);
    const flow: Flow = {
      ...structuredClone(source),
      id: newId('f'),
      isExample: false,
      name: `${source.name} (copy)`,
      createdBy: userId,
      updatedAt: Date.now(),
    };
    db.flows.push(flow);
    persist();
    return flow;
  },

  /** El servidor real valida el formato con engine; la demo revisa lo mínimo. */
  importFlow(userId: string, input: FlowImport): { flow: Flow; clearedConnections: number } {
    requirePermission(userId, 'flows.create');
    const name = input.name.trim();
    if (!name) throw new ApiError('invalid', 'The flow needs a name.');
    if (!input.definition || typeof input.definition.start !== 'string' || typeof input.definition.nodes !== 'object' || input.definition.nodes === null) {
      throw new ApiError('invalid', "This file doesn't have a Botear flow.");
    }
    const definition = normalizeDefinition(structuredClone(input.definition));
    let clearedConnections = 0;
    for (const node of Object.values(definition.nodes)) {
      if (node.kind !== 'api' && node.kind !== 'ai') continue;
      const list = node.kind === 'api' ? db.apiConnections : db.aiConnections;
      if (node.connectionId && !list.some((item) => item.id === node.connectionId)) {
        node.connectionId = '';
        clearedConnections++;
      }
    }
    const flow: Flow = {
      id: newId('f'),
      isExample: false,
      name: name.slice(0, 100),
      description: input.description.trim().slice(0, 500),
      createdBy: userId,
      updatedAt: Date.now(),
      definition,
    };
    db.flows.push(flow);
    persist();
    return { flow, clearedConnections };
  },

  deleteFlow(userId: string, flowId: string): void {
    const flow = getFlow(flowId);
    if (flow.isExample) throw new ApiError('forbidden', "Example flows can't be deleted.");
    requirePermission(userId, 'flows.delete');
    if (db.bots.some((item) => item.flowId === flowId)) {
      throw new ApiError('conflict', "This flow can't be deleted because a bot uses it.");
    }
    db.flows = db.flows.filter((item) => item.id !== flowId);
    persist();
  },

  /** Nunca llama a la API: usa la respuesta de ejemplo o el resultado elegido. */
  simulate(definition: FlowDefinition, state: SimulationState, input: string, apiMode: ApiTestMode = 'sample'): SimulationResult {
    assertValid(definition);
    return stepFlow(definition, state, input, apiMode);
  },

  /** La URL no se puede apuntar a otro servidor sin que lo decida el dueño: por eso solo él las administra. */
  saveApiConnection(
    userId: string,
    connectionId: string | null,
    input: { name: string; baseUrl: string; authHeader: string; secret: string },
  ): ApiConnection {
    requireOwner(userId);
    const existing = connectionId ? getApiConnection(connectionId) : null;
    const values = apiConnectionInput(input, !!existing?.secretSet);
    // Otro servidor no recibe el secreto del anterior: hay que cargarlo de nuevo.
    if (existing?.secretSet && existing.baseUrl !== values.baseUrl && !input.secret.trim() && values.authHeader) {
      throw new ApiError('invalid', 'Enter the secret again to use it with the new URL.');
    }
    if (existing) {
      Object.assign(existing, values);
      persist();
      return existing;
    }
    const connection: ApiConnection = { id: newId('api'), ...values, endpoints: [] };
    db.apiConnections.push(connection);
    persist();
    return connection;
  },

  deleteApiConnection(userId: string, connectionId: string): void {
    requireOwner(userId);
    getApiConnection(connectionId);
    const used = db.flows.find(
      (flow) => !flow.isExample && Object.values(flow.definition.nodes).some((node) => node.kind === 'api' && node.connectionId === connectionId),
    );
    if (used) throw new ApiError('conflict', `“${used.name}” uses this connection.`);
    db.apiConnections = db.apiConnections.filter((item) => item.id !== connectionId);
    persist();
  },

  saveAiConnection(userId: string, connectionId: string | null, input: AiConnectionInput): AiConnection {
    requireOwner(userId);
    const existing = connectionId ? getAiConnection(connectionId) : null;
    const values = aiConnectionValues(existing, input);
    if (existing) {
      Object.assign(existing, values);
      persist();
      return existing;
    }
    const connection: AiConnection = { id: newId('ai'), ...values };
    db.aiConnections.push(connection);
    persist();
    return connection;
  },

  // Tokens de la demo: solo en memoria y de cada persona, sea cual sea su rol. En la demo no hay servidor MCP.
  listTokens(userId: string): { tokens: ApiToken[] } {
    getUser(userId);
    return { tokens: tokens.filter((item) => item.userId === userId).map(({ value: _value, userId: _userId, ...token }) => token) };
  },

  createToken(userId: string, input: { name: string; expiresInDays: number }): { token: ApiToken; value: string } {
    getUser(userId);
    const name = input.name.trim();
    if (!name) throw new ApiError('invalid', 'Give the token a name.');
    if ([...name].length > 60) throw new ApiError('invalid', 'The name can have up to 60 characters.');
    if (!Number.isInteger(input.expiresInDays) || input.expiresInDays < 0 || input.expiresInDays > 365) {
      throw new ApiError('invalid', 'The token can last up to 365 days, or never expire.');
    }
    if (tokens.filter((item) => item.userId === userId).length >= 20) throw new ApiError('conflict', 'You can have up to 20 tokens. Delete one you no longer use.');
    const bytes = crypto.getRandomValues(new Uint8Array(32));
    const value = 'btr_' + btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    const now = new Date();
    const token: ApiToken = {
      id: newId('tok'),
      name,
      prefix: value.slice(0, 8),
      createdAt: now.toISOString(),
      lastUsedAt: null,
      expiresAt: input.expiresInDays ? new Date(now.getTime() + input.expiresInDays * 86_400_000).toISOString() : null,
    };
    tokens.push({ ...token, value, userId });
    return { token, value };
  },

  deleteToken(userId: string, tokenId: string): void {
    getUser(userId);
    // El token de otra persona no se encuentra, como en el servidor.
    if (!tokens.some((item) => item.id === tokenId && item.userId === userId)) throw new ApiError('not_found', "Couldn't find the token.");
    tokens = tokens.filter((item) => item.id !== tokenId);
  },

  deleteAiConnection(userId: string, connectionId: string): void {
    requireOwner(userId);
    getAiConnection(connectionId);
    const used = db.flows.find(
      (flow) => !flow.isExample && Object.values(flow.definition.nodes).some((node) => (node as { kind?: string; connectionId?: string }).kind === 'ai' && (node as { connectionId?: string }).connectionId === connectionId),
    );
    if (used) throw new ApiError('conflict', `“${used.name}” uses this connection.`);
    db.aiConnections = db.aiConnections.filter((item) => item.id !== connectionId);
    for (const task of Object.keys(db.aiTasks) as AiTask[]) if (db.aiTasks[task] === connectionId) db.aiTasks[task] = '';
    persist();
  },

  saveAiTasks(userId: string, tasks: AiTasks): { tasks: AiTasks } {
    requireOwner(userId);
    for (const connectionId of Object.values(tasks)) if (connectionId) getAiConnection(connectionId);
    db.aiTasks = { ...NO_TASKS, ...tasks };
    persist();
    return { tasks: db.aiTasks };
  },

  /** La demo no llama a proveedores de IA: no tiene dónde guardar una clave de forma segura. */
  flowAssistant(
    userId: string,
    connectionId: string,
    _messages: FlowAssistantMessage[],
    _definition: FlowDefinition | null,
    _repliesConnectionId?: string,
  ): FlowAssistantResult {
    requireOwner(userId);
    getAiConnection(connectionId);
    throw new ApiError('invalid', "The demo doesn't call AI providers. Install Botear to create flows with AI.");
  },

  assistantTurn(userId: string, connectionId: string, _messages: AssistantMessage[]): AssistantTurn {
    requireOwner(userId);
    getAiConnection(connectionId);
    throw new ApiError('invalid', "The demo doesn't call AI providers. Install Botear to use the assistant.");
  },

  listAiModels(userId: string, input: AiModelsInput): { models: AiModel[] } {
    requireOwner(userId);
    if (!AI_PROVIDERS.some((item) => item.id === input.provider)) throw new ApiError('invalid', 'Choose a provider.');
    const models = DEMO_MODELS[input.provider];
    if (!models) throw new ApiError('invalid', "The demo doesn't call AI providers, so it can't list these models. Write the model name.");
    return { models };
  },

  testAiDraft(userId: string, connectionId: string | null, input: AiConnectionInput): { reply: string } {
    requireOwner(userId);
    aiConnectionValues(connectionId ? getAiConnection(connectionId) : null, input);
    throw new ApiError('upstream', "The demo doesn't call AI providers. Install Botear to test the connection.");
  },

  testAiConnection(userId: string, connectionId: string): { reply: string } {
    requireOwner(userId);
    getAiConnection(connectionId);
    throw new ApiError('invalid', "The demo doesn't call AI providers. Install Botear to test the connection.");
  },

  /** De un ejemplo de respuesta se guarda solo la forma. Editar uno detectado lo vuelve propio del usuario. */
  saveApiEndpoint(
    userId: string,
    connectionId: string,
    endpointId: string | null,
    input: { method: ApiEndpoint['method']; path: string; description: string; responseExample: string; addedBy?: string },
  ): void {
    requireOwner(userId);
    const connection = getApiConnection(connectionId);
    connection.endpoints = withEndpoint(connection.endpoints, endpointId, input, () => newId('ep'));
    persist();
  },

  deleteApiEndpoint(userId: string, connectionId: string, endpointId: string): void {
    requireOwner(userId);
    const connection = getApiConnection(connectionId);
    connection.endpoints = withoutEndpoint(connection.endpoints, endpointId);
    persist();
  },

  /**
   * El documento manda sobre lo detectado antes; lo que cargó el usuario no se toca. La demo no
   * sale a internet: por URL solo encuentra el documento de su API de ejemplo.
   */
  detectApiEndpoints(userId: string, connectionId: string, source: OpenApiSource, addedBy?: string): DetectResult {
    requireOwner(userId);
    const connection = getApiConnection(connectionId);
    let document: string;
    let url: string | null = null;
    if ('url' in source) {
      const start = (source.url.trim() || connection.baseUrl).replace(/\/+$/, '');
      let host = '';
      try {
        host = new URL(start).host;
      } catch {
        throw new ApiError('invalid', 'Enter a valid URL that starts with https://.');
      }
      if (host !== DEMO_API_HOST) {
        throw new ApiError('not_found', `No OpenAPI document found at ${start}. The demo only reaches its sample API: paste the document to try another one.`);
      }
      document = DEMO_OPENAPI;
      url = `https://${DEMO_API_HOST}/openapi.json`;
    } else {
      document = source.document;
    }
    const result = withDetectedEndpoints(connection.endpoints, document, () => newId('ep'), {
      baseUrl: connection.baseUrl,
      documentUrl: url ?? undefined,
    }, addedBy);
    connection.endpoints = result.endpoints;
    persist();
    return { detected: result.detected, skipped: result.skipped, url };
  },

  createTemplate(
    userId: string,
    botId: string,
    input: TemplateContent & { name: string; language: string },
  ): MessageTemplate {
    requirePermission(userId, 'bots.edit');
    const accountId = requireTemplateAccount(getBot(botId));
    const name = input.name.trim();
    const nameIssue = validateTemplateName(name);
    if (nameIssue) throw new ApiError('invalid', nameIssue);
    const content = cleanTemplateContent(input);
    if (db.templates.some((item) => item.accountId === accountId && item.name === name && item.language === input.language)) {
      throw new ApiError('conflict', 'This account already has a template with that name and language.');
    }
    const template: MessageTemplate = {
      ...content,
      id: newId('t'),
      accountId,
      name,
      language: input.language,
      status: 'pending',
      rejectedReason: null,
      updatedAt: Date.now(),
    };
    db.templates.push(template);
    persist();
    return template;
  },

  /** Meta no deja editar mientras revisa, ni cambiar la categoría de uno aprobado. Editar vuelve a revisión. */
  updateTemplate(userId: string, templateId: string, input: TemplateContent): void {
    requirePermission(userId, 'bots.edit');
    const template = getTemplate(templateId);
    if (template.status === 'pending') throw new ApiError('conflict', "A template can't be edited while it's in review.");
    if (template.status === 'approved' && input.category !== template.category) {
      throw new ApiError('invalid', "An approved template's category can't change.");
    }
    Object.assign(template, cleanTemplateContent(input), { status: 'pending', rejectedReason: null, updatedAt: Date.now() });
    persist();
  },

  deleteTemplate(userId: string, templateId: string): void {
    requirePermission(userId, 'bots.edit');
    getTemplate(templateId);
    db.templates = db.templates.filter((item) => item.id !== templateId);
    persist();
  },

  /** En el producto real, el estado llega de Meta. Acá solo verifica el acceso. */
  syncTemplates(userId: string, botId: string): void {
    requirePermission(userId, 'bots.view');
    requireTemplateAccount(getBot(botId));
  },

  /** Solo existe en la demo: reemplaza a la revisión de Meta. */
  simulateTemplateReview(templateId: string, approved: boolean): void {
    const template = getTemplate(templateId);
    template.status = approved ? 'approved' : 'rejected';
    template.rejectedReason = approved ? null : 'Meta found content that does not follow its template guidelines.';
    template.updatedAt = Date.now();
    persist();
  },

  createBot(userId: string, input: { name: string; flowId: string; service: ServiceId }): Bot {
    requirePermission(userId, 'bots.create');
    if (!input.name.trim()) throw new ApiError('invalid', 'The bot needs a name.');
    if (getFlow(input.flowId).isExample) throw new ApiError('invalid', 'Choose one of your flows.');
    if (!SERVICES[input.service]) throw new ApiError('invalid', 'Choose a service.');
    const bot: Bot = {
      id: newId('b'),
      name: input.name.trim(),
      service: input.service,
      flowId: input.flowId,
      status: 'active',
      connection: { values: {}, secretsSet: [], status: 'not_configured', address: null, webhookToken: newWebhookToken() },
    };
    db.bots.push(bot);
    persist();
    return bot;
  },

  updateBot(userId: string, botId: string, changes: { name: string; flowId: string }): void {
    const bot = getBot(botId);
    requirePermission(userId, 'bots.edit');
    if (!changes.name.trim()) throw new ApiError('invalid', 'The bot needs a name.');
    if (getFlow(changes.flowId).isExample) throw new ApiError('invalid', 'Choose one of your flows.');
    bot.name = changes.name.trim();
    bot.flowId = changes.flowId;
    persist();
  },

  /** Un secreto vacío conserva el que ya estaba. La demo no guarda su valor: solo registra que existe. */
  saveBotConnection(
    userId: string,
    botId: string,
    input: { values: Record<string, string>; secrets: Record<string, string> },
  ): void {
    const bot = getBot(botId);
    requirePermission(userId, 'bots.edit');
    const values: Record<string, string> = {};
    const secretsSet = new Set(bot.connection.secretsSet);
    for (const field of SERVICES[bot.service].fields) {
      if (field.secret) {
        if (input.secrets[field.id]?.trim()) secretsSet.add(field.id);
        continue;
      }
      const value = input.values[field.id]?.trim() ?? '';
      if (value && field.pattern && !field.pattern.regex.test(value)) {
        throw new ApiError('invalid', field.pattern.message);
      }
      if (value) values[field.id] = value;
    }
    const connection = { values, secretsSet: [...secretsSet] };
    bot.connection = {
      ...connection,
      status: connectionStatus(bot.service, connection),
      // Otro número no conserva el que se había leído.
      address: values.phoneNumberId === bot.connection.values.phoneNumberId ? bot.connection.address : null,
      webhookToken: bot.connection.webhookToken,
    };
    persist();
  },

  /** En la demo no se llama al servicio: cambia el estado e inventa un número reservado para ficción. */
  testBotConnection(userId: string, botId: string): void {
    const bot = getBot(botId);
    requirePermission(userId, 'bots.edit');
    if (bot.connection.status === 'not_configured') {
      throw new ApiError('invalid', 'Complete the required connection details first.');
    }
    bot.connection.status = 'connected';
    bot.connection.address ??= `+1 555-555-01${(bot.connection.values.phoneNumberId ?? '').slice(-2).padStart(2, '0')}`;
    persist();
  },

  deleteBot(userId: string, botId: string): void {
    getBot(botId);
    requirePermission(userId, 'bots.delete');
    const removed = db.conversations.filter((item) => item.botId === botId).map((item) => item.id);
    db.messages = db.messages.filter((message) => !removed.includes(message.conversationId));
    db.conversations = db.conversations.filter((item) => item.botId !== botId);
    db.bots = db.bots.filter((bot) => bot.id !== botId);
    for (const role of db.roles) {
      delete role.conversationOverrides[botId];
    }
    persist();
  },

  setBotStatus(userId: string, botId: string, status: Bot['status']): void {
    const bot = getBot(botId);
    requireOwner(userId);
    bot.status = status;
    persist();
  },

  /**
   * Una conversación con el bot sigue con el bot. Si esperaba a alguien, ahora la atiende quien la
   * tiene; si la atendía una persona y queda sin nadie, vuelve a esperar a alguien.
   */
  assignConversation(userId: string, conversationId: string, assigneeId: string | null): void {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.edit', conversation.botId);
    if (assigneeId && !canOnBot(assigneeId, 'conversations.create', conversation.botId)) {
      throw new ApiError('invalid', "That member can't answer conversations on this bot.");
    }
    conversation.assignedTo = assigneeId;
    if (!assigneeId && conversation.handledBy === 'agent') conversation.handledBy = 'waiting';
    if (assigneeId && conversation.handledBy === 'waiting') conversation.handledBy = 'agent';
    persist();
  },

  takeOverConversation(userId: string, conversationId: string): void {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.edit', conversation.botId);
    // Si quien la toma no puede responder y nadie la tiene, queda esperando a alguien que pueda.
    if (!conversation.assignedTo && canOnBot(userId, 'conversations.create', conversation.botId)) conversation.assignedTo = userId;
    conversation.handledBy = conversation.assignedTo ? 'agent' : 'waiting';
    persist();
  },

  /** El bot sigue desde el próximo mensaje del contacto. La asignación se conserva. */
  handBackConversation(userId: string, conversationId: string): void {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.edit', conversation.botId);
    conversation.handledBy = 'bot';
    persist();
  },

  /** Responder toma la conversación: el bot deja de contestar y, si nadie la tenía, queda asignada a quien respondió. */
  reply(userId: string, conversationId: string, body: string): Message {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.create', conversation.botId);
    if (!body.trim()) throw new ApiError('invalid', 'Write a message.');
    const service = SERVICES[getBot(conversation.botId).service];
    const outsideWindow =
      service.replyWindowMs !== null &&
      (conversation.lastInboundAt === null || Date.now() - conversation.lastInboundAt > service.replyWindowMs);
    const message: Message = {
      id: newId('m'),
      conversationId,
      direction: 'out',
      author: { kind: 'human', userId, name: getUser(userId).name },
      body: body.trim(),
      status: outsideWindow ? 'failed' : 'delivered',
      error: outsideWindow ? `${service.provider} rejected the message: more than 24 hours have passed since the contact last wrote.` : null,
      createdAt: Date.now(),
    };
    db.messages.push(message);
    // Un mensaje rechazado nunca llegó, así que no cambia quién atiende.
    if (!outsideWindow) {
      conversation.handledBy = 'agent';
      conversation.assignedTo ??= userId;
    }
    persist();
    return message;
  },

  deleteConversation(userId: string, conversationId: string): void {
    requireOnBot(userId, 'conversations.delete', getConversation(conversationId).botId);
    db.messages = db.messages.filter((message) => message.conversationId !== conversationId);
    db.conversations = db.conversations.filter((item) => item.id !== conversationId);
    persist();
  },

  /** Solo existe en la demo: reemplaza al webhook de Meta. */
  simulateInbound(conversationId: string, body: string): void {
    const conversation = getConversation(conversationId);
    const bot = getBot(conversation.botId);
    if (!body.trim()) throw new ApiError('invalid', 'Write a message.');
    const now = Date.now();
    conversation.lastInboundAt = now;
    db.messages.push({
      id: newId('m'),
      conversationId,
      direction: 'in',
      author: { kind: 'contact' },
      body: body.trim(),
      status: null,
      error: null,
      createdAt: now,
    });
    if (bot.status === 'active' && conversation.handledBy === 'bot') {
      const result = stepFlow(getFlow(bot.flowId).definition, { nodeId: conversation.currentNode, variables: conversation.variables }, body);
      conversation.currentNode = result.state.nodeId;
      conversation.variables = result.state.variables ?? {};
      if (result.handoff) conversation.handledBy = 'waiting';
      for (const reply of result.replies) {
        db.messages.push({
          id: newId('m'),
          conversationId,
          direction: 'out',
          author: { kind: 'bot' },
          body: reply,
          status: 'delivered',
          error: null,
          createdAt: now + 1,
        });
      }
    }
    persist();
  },

  /** Solo existe en la demo: crea un contacto para probar el bot desde cero. */
  simulateNewContact(botId: string): Conversation {
    getBot(botId);
    const number = 1000 + db.conversations.length * 7;
    const conversation: Conversation = {
      id: newId('c'),
      botId,
      contactName: `Contact ${number}`,
      contact: `549115550${number}`,
      currentNode: null,
      variables: {},
      handledBy: 'bot',
      assignedTo: null,
      lastInboundAt: null,
    };
    db.conversations.push(conversation);
    persist();
    return conversation;
  },
};
