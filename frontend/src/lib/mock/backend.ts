// Backend simulado. Aplica las mismas reglas que tendrá `flows`, incluida la
// validación de permisos, y guarda los datos en el navegador.
import type {
  AiConnection,
  AiConnectionInput,
  ApiConnection,
  ApiEndpoint,
  ApiTestMode,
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
  Role,
  RoleAccess,
  ServiceId,
  Snapshot,
  SimulationResult,
  SimulationState,
  TemplateContent,
} from '../types';
import { withDetectedEndpoints, withEndpoint, withoutEndpoint } from '../apiEndpoints';
import { MAX_ROLE_NAME, normalizeAccess, roleCanOnBot, roleHas } from '../permissions';
import { SERVICES, templateAccount } from '../services';
import { templateVariables, validateTemplateContent, validateTemplateName } from '../templates';
import { AI_PROVIDERS, OWNER_ROLE } from '../types';
import { stepFlow, validateFlow } from './engine';
import { createSeed, type MockDb } from './seed';

const STORAGE_KEY = 'botear-demo-v10';

import { ApiError } from '../errors';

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

function persist(): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(db));
  } catch {
    // Ver `load`.
  }
}

let counter = 0;
const newId = (prefix: string) => `${prefix}-${Date.now().toString(36)}${(counter++).toString(36)}`;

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
const getUser = (id: string) => find(db.users.find((user) => user.id === id), 'the user');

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

function requireOwner(userId: string): void {
  if (getUser(userId).role !== OWNER_ROLE) {
    throw new ApiError('forbidden', 'Only the organization owner can do this.');
  }
}

/** El rol tiene que existir. El del dueño no se asigna. */
function assignableRole(role: string | null): string | null {
  if (role === OWNER_ROLE) throw new ApiError('invalid', "The owner's role can't be changed or assigned.");
  if (role !== null && !db.roles.some((item) => item.id === role)) throw new ApiError('invalid', "That role doesn't exist.");
  return role;
}

/**
 * Un asesor puede perder el acceso a un bot. Sus conversaciones vuelven a esperar a un
 * asesor, porque si no el contacto queda sin respuesta: el bot no contesta y él no puede.
 */
function releaseLostAssignments(): void {
  for (const conversation of db.conversations) {
    if (!conversation.assignedTo) continue;
    const assignee = db.users.find((user) => user.id === conversation.assignedTo);
    if (assignee && roleCanOnBot(db.roles, assignee.role, 'conversations.create', conversation.botId)) continue;
    conversation.assignedTo = null;
    if (conversation.handledBy === 'agent') conversation.handledBy = 'waiting';
  }
}

function roleDetails(input: { name: string; description: string }, roleId: string | null) {
  const name = input.name.trim();
  if (!name) throw new ApiError('invalid', 'The role needs a name.');
  if (name.length > MAX_ROLE_NAME) throw new ApiError('invalid', `Keep the role name under ${MAX_ROLE_NAME} characters.`);
  const taken = (other: string) => other.toLowerCase() === name.toLowerCase();
  if (taken('Owner') || db.roles.some((role) => role.id !== roleId && taken(role.name))) {
    throw new ApiError('conflict', 'A role with that name already exists.');
  }
  return { name, description: input.description.trim() };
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
  if (authHeader && !hasSecret) throw new ApiError('invalid', 'Enter the secret for that header.');
  if (!authHeader && input.secret.trim()) throw new ApiError('invalid', 'Enter the header that carries the secret.');
  return { name, baseUrl, authHeader, secretSet: !!authHeader && hasSecret };
}

/** Mismas reglas que el servicio ai, salvo la revisión de direcciones, que hace el servidor. */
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
  return { name, provider: provider.id, model, baseUrl, secretSet: !!secret || hadSecret };
}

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

export const backend = {
  reset(): void {
    db = createSeed();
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
      templates: canSeeBots ? db.templates : [],
    };
  },

  updateOrganization(userId: string, changes: Organization): void {
    requireOwner(userId);
    if (!changes.name.trim()) throw new ApiError('invalid', 'The organization needs a name.');
    db.organization = { name: changes.name.trim(), timeZone: changes.timeZone };
    persist();
  },

  addMember(userId: string, input: { name: string; email: string; role: string | null }): void {
    requireOwner(userId);
    const email = input.email.trim().toLowerCase();
    if (!input.name.trim()) throw new ApiError('invalid', 'The member needs a name.');
    if (!/^\S+@\S+\.\S+$/.test(email)) throw new ApiError('invalid', 'Enter a valid email address.');
    assignableRole(input.role);
    if (db.users.some((user) => user.email === email)) {
      throw new ApiError('conflict', 'A member with that email already exists.');
    }
    db.users.push({ id: newId('u'), name: input.name.trim(), email, role: input.role });
    persist();
  },

  removeMember(userId: string, memberId: string): void {
    requireOwner(userId);
    if (getUser(memberId).role === OWNER_ROLE) throw new ApiError('invalid', "The owner can't be removed.");
    db.users = db.users.filter((user) => user.id !== memberId);
    releaseLostAssignments();
    persist();
  },

  setMemberRole(userId: string, memberId: string, role: string | null): void {
    requireOwner(userId);
    const member = getUser(memberId);
    assignableRole(member.role);
    member.role = assignableRole(role);
    releaseLostAssignments();
    persist();
  },

  /** Un rol nuevo no puede hacer nada hasta que el dueño le asigne permisos. */
  createRole(userId: string, input: { name: string; description: string }): Role {
    requireOwner(userId);
    const role: Role = { id: newId('r'), ...roleDetails(input, null), permissions: [], conversationDefault: [], conversationOverrides: {} };
    db.roles.push(role);
    persist();
    return role;
  },

  updateRole(userId: string, roleId: string, input: { name: string; description: string }): void {
    requireOwner(userId);
    const role = find(db.roles.find((item) => item.id === roleId), 'the role');
    Object.assign(role, roleDetails(input, roleId));
    persist();
  },

  deleteRole(userId: string, roleId: string): void {
    requireOwner(userId);
    find(db.roles.find((item) => item.id === roleId), 'the role');
    const members = db.users.filter((user) => user.role === roleId).length;
    if (members > 0) throw new ApiError('conflict', 'Change the role of its members before deleting it.');
    db.roles = db.roles.filter((item) => item.id !== roleId);
    persist();
  },

  /** Cambia los permisos de los roles incluidos, incluidos los de conversaciones por bot. Aplica a todos los usuarios con ese rol. */
  saveRoleAccess(userId: string, changes: Record<string, Partial<RoleAccess>>): void {
    requireOwner(userId);
    const next = Object.entries(changes).map(([roleId, access]) => {
      const role = db.roles.find((item) => item.id === roleId);
      if (!role) throw new ApiError('invalid', "That role can't be changed.");
      if (Object.keys(access.conversationOverrides ?? {}).some((id) => !db.bots.some((bot) => bot.id === id))) {
        throw new ApiError('invalid', "One of those bots doesn't exist.");
      }
      return { role, access };
    });
    for (const { role, access } of next) {
      Object.assign(role, normalizeAccess({ ...role, ...access }));
    }
    releaseLostAssignments();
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

  saveFlow(userId: string, flowId: string, changes: { name: string; definition: FlowDefinition }): Flow {
    const flow = getFlow(flowId);
    if (flow.isExample) throw new ApiError('forbidden', 'Example flows are read-only.');
    requirePermission(userId, 'flows.edit');
    if (!changes.name.trim()) throw new ApiError('invalid', 'The flow needs a name.');
    assertValid(changes.definition);
    for (const node of Object.values(changes.definition.nodes)) {
      if (node.kind === 'api') getApiConnection(node.connectionId);
    }
    flow.name = changes.name.trim();
    flow.definition = changes.definition;
    flow.updatedAt = Date.now();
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
    const values = aiConnectionInput(input, !!existing?.secretSet);
    // Otro servidor no recibe la clave del anterior: hay que cargarla de nuevo.
    if (existing?.secretSet && existing.baseUrl !== values.baseUrl && !input.secret.trim()) {
      throw new ApiError('invalid', 'Enter the API key again to use it with the new URL.');
    }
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

  deleteAiConnection(userId: string, connectionId: string): void {
    requireOwner(userId);
    getAiConnection(connectionId);
    const used = db.flows.find(
      (flow) => !flow.isExample && Object.values(flow.definition.nodes).some((node) => (node as { kind?: string; connectionId?: string }).kind === 'ai' && (node as { connectionId?: string }).connectionId === connectionId),
    );
    if (used) throw new ApiError('conflict', `“${used.name}” uses this connection.`);
    db.aiConnections = db.aiConnections.filter((item) => item.id !== connectionId);
    persist();
  },

  /** La demo no llama a proveedores de IA: no tiene dónde guardar una clave de forma segura. */
  flowAssistant(
    userId: string,
    connectionId: string,
    _messages: FlowAssistantMessage[],
    _definition: FlowDefinition | null,
  ): FlowAssistantResult {
    requireOwner(userId);
    getAiConnection(connectionId);
    throw new ApiError('invalid', "The demo doesn't call AI providers. Install Botear to create flows with AI.");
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
    input: { method: ApiEndpoint['method']; path: string; description: string; responseExample: string },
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

  /** El documento manda sobre lo detectado antes; lo que cargó el usuario no se toca. */
  detectApiEndpoints(userId: string, connectionId: string, document: string): { detected: number; skipped: number } {
    requireOwner(userId);
    const connection = getApiConnection(connectionId);
    const result = withDetectedEndpoints(connection.endpoints, document, () => newId('ep'));
    connection.endpoints = result.endpoints;
    persist();
    return { detected: result.detected, skipped: result.skipped };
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

  /** Asignar no cambia quién atiende: una conversación con el bot sigue con el bot. */
  assignConversation(userId: string, conversationId: string, assigneeId: string | null): void {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.edit', conversation.botId);
    if (assigneeId && !canOnBot(assigneeId, 'conversations.create', conversation.botId)) {
      throw new ApiError('invalid', "That member can't answer conversations on this bot.");
    }
    conversation.assignedTo = assigneeId;
    persist();
  },

  takeOverConversation(userId: string, conversationId: string): void {
    const conversation = getConversation(conversationId);
    requireOnBot(userId, 'conversations.edit', conversation.botId);
    conversation.handledBy = 'agent';
    if (!conversation.assignedTo && canOnBot(userId, 'conversations.create', conversation.botId)) conversation.assignedTo = userId;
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
