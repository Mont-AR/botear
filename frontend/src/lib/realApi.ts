// API real: los servicios de Botear a través del gateway (`/api`). La sesión va en una
// cookie HttpOnly que pone el gateway; el JavaScript nunca ve el token.
import type { Api, SetupInput, SetupStatus } from './api';
import { withDetectedEndpoints, withEndpoint, withoutEndpoint } from './apiEndpoints';
import { NO_TASKS } from './aiTasks';
import { ApiError } from './errors';
import type { AuthorizeInfo, AuthorizeRequest, ConnectedApp } from './oauth';
import { OWNER_ROLE } from './types';
import type { AiConnection, AiTasks, ApiConnection, ApiEndpoint, Bot, Conversation, Flow, Message, Organization, Role, Snapshot, User } from './types';

const BASE = '/api';

type ErrorCode = ApiError['code'];
const CODES: ErrorCode[] = ['forbidden', 'not_found', 'invalid', 'conflict', 'unauthorized', 'unavailable', 'rate_limited', 'unverified'];

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(BASE + path, {
      method,
      credentials: 'same-origin',
      // El gateway exige este encabezado en los cambios: un formulario de otro sitio no puede mandarlo.
      headers: { 'Content-Type': 'application/json', 'X-Botear-Client': 'web' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError('unavailable', "Botear isn't responding. Check your connection and try again.");
  }
  if (res.status === 204) return undefined as T;
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    // Sin cuerpo JSON: se usa el mensaje genérico.
  }
  if (!res.ok) {
    const error = (data as { error?: { code?: string; message?: string } } | null)?.error;
    const code = CODES.includes(error?.code as ErrorCode)
      ? (error!.code as ErrorCode)
      : res.status === 401
        ? 'unauthorized'
        : res.status >= 500
          ? 'unavailable'
          : 'invalid';
    throw new ApiError(code, error?.message || 'Something went wrong. Please try again.');
  }
  return data as T;
}

const unavailable = async (): Promise<never> => {
  throw new ApiError('invalid', "This isn't available in this installation yet.");
};

const id = encodeURIComponent;

// El servidor pone el id de los endpoints nuevos.
const serverId = () => '';

async function connection(connectionId: string): Promise<ApiConnection> {
  const { connections } = await request<{ connections: ApiConnection[] }>('GET', '/api-connections');
  const found = connections.find((item) => item.id === connectionId);
  if (!found) throw new ApiError('not_found', "Couldn't find the API connection.");
  return found;
}

/** Los cambios de endpoints de cada conexión que salen de esta pestaña van de a uno. */
const endpointChanges = new Map<string, Promise<unknown>>();

/**
 * Cambia la lista de endpoints a partir de la que hay guardada. El servidor la guarda entera: si otra
 * persona la cambió entre que se leyó y se guardó, se lee y se cambia de nuevo.
 */
function changeEndpoints<T>(connectionId: string, change: (current: ApiConnection) => { endpoints: ApiEndpoint[]; result: T }): Promise<T> {
  const run = async () => {
    for (let left = 3; ; left -= 1) {
      const current = await connection(connectionId);
      const { endpoints, result } = change(current);
      try {
        await request('PUT', `/api-connections/${id(connectionId)}/endpoints`, { endpoints, version: current.endpointsVersion });
        return result;
      } catch (error) {
        if (left === 0 || !(error instanceof ApiError) || error.code !== 'conflict') throw error;
      }
    }
  };
  const turn = (endpointChanges.get(connectionId) ?? Promise.resolve()).then(run, run);
  endpointChanges.set(connectionId, turn);
  return turn;
}

interface ServerUser {
  id: string;
  name: string;
  email: string;
  role: string | null;
}

const toUser = (user: ServerUser): User => ({ ...user, role: user.role === 'owner' ? OWNER_ROLE : user.role });

export const auth = {
  status: () => request<SetupStatus>('GET', '/setup'),
  setup: async (input: SetupInput) => {
    await request('POST', '/setup', input);
  },
  login: async (email: string, password: string) => {
    await request('POST', '/login', { email, password });
  },
  logout: async () => {
    await request('POST', '/logout');
  },
  /** Valida el pedido de una app que quiere conectarse por OAuth y dice cuál es. */
  checkAuthorization: (input: AuthorizeRequest) => request<AuthorizeInfo>('POST', '/oauth/check', input),
  /** Aprueba la conexión, para esa organización o la de la sesión. Devuelve adónde volver, con el código. */
  approveAuthorization: (input: AuthorizeRequest & { orgId: string }) => request<{ redirectTo: string }>('POST', '/oauth/approve', input),
  /** Rechaza la conexión. Devuelve adónde volver, con el error para la app. */
  denyAuthorization: (input: AuthorizeRequest) => request<{ redirectTo: string }>('POST', '/oauth/deny', input),
  /** Las apps conectadas por OAuth. `available`: si se ofrece OAuth en esta dirección. */
  connectedApps: () => request<{ apps: ConnectedApp[]; available: boolean }>('GET', '/me/apps'),
  /** Desconecta una app: sus tokens dejan de andar. */
  disconnectApp: async (appId: string) => {
    await request('DELETE', `/me/apps/${encodeURIComponent(appId)}`);
  },
};

async function snapshot(): Promise<Snapshot> {
  const [me, team, roles, flows, bots, inbox, apis, ais] = await Promise.all([
    request<{ user: ServerUser; organization: Organization }>('GET', '/me'),
    request<{ members: ServerUser[] }>('GET', '/members'),
    request<{ roles: Role[] }>('GET', '/roles'),
    // `options` trae id y nombre de cada flujo para quien ve bots, aunque no vea flujos.
    request<{ flows: Flow[]; options: Snapshot['flowOptions']; examples: Flow[] }>('GET', '/flows'),
    request<{ bots: Bot[] }>('GET', '/bots'),
    request<{ conversations: Conversation[]; messages: Message[]; hidden?: number }>('GET', '/conversations'),
    request<{ connections: ApiConnection[] }>('GET', '/api-connections'),
    request<{ connections: AiConnection[]; tasks?: AiTasks }>('GET', '/ai-connections'),
  ]);
  const members = team.members.map(toUser);
  const names = new Map(members.map((member) => [member.id, member.name]));
  return {
    user: toUser(me.user),
    organization: me.organization,
    roles: roles.roles,
    members,
    examples: flows.examples,
    flows: flows.flows,
    flowOptions: flows.options,
    bots: bots.bots,
    conversations: inbox.conversations,
    hiddenConversations: inbox.hidden ?? 0,
    messages: inbox.messages.map((message) =>
      message.author.kind === 'human'
        ? { ...message, author: { ...message.author, name: names.get(message.author.userId) ?? 'Team member' } }
        : message,
    ),
    apiConnections: apis.connections,
    aiConnections: ais.connections,
    aiTasks: { ...NO_TASKS, ...ais.tasks },
    templates: [],
  };
}

export const realApi: Api = {
  demo: {
    reset: unavailable,
    inbound: unavailable,
    newContact: unavailable,
    reviewTemplate: unavailable,
  },

  snapshot,

  updateOrganization: async (changes) => {
    await request('PUT', '/organization', changes);
  },
  listTokens: () => request('GET', '/me/tokens'),
  createToken: (input) => request('POST', '/me/tokens', input),
  deleteToken: async (tokenId) => {
    await request('DELETE', `/me/tokens/${id(tokenId)}`);
  },

  createFlow: (name) => request('POST', '/flows', { name }),
  saveFlow: (flowId, changes) => request('PUT', `/flows/${id(flowId)}`, changes),
  duplicateFlow: (flowId) => request('POST', `/flows/${id(flowId)}/duplicate`),
  importFlow: (input) => request('POST', '/flows/import', input),
  deleteFlow: async (flowId) => {
    await request('DELETE', `/flows/${id(flowId)}`);
  },
  simulate: (definition, state, input, apiMode) => request('POST', '/flows/simulate', { definition, state, input, apiMode }),
  flowAssistant: (connectionId, messages, definition, repliesConnectionId) =>
    request('POST', '/flows/assistant', { connectionId, repliesConnectionId, messages, definition }),

  saveAiConnection: (connectionId, input) =>
    connectionId
      ? request('PUT', `/ai-connections/${id(connectionId)}`, input)
      : request('POST', '/ai-connections', input),
  saveAiTasks: (tasks) => request('PUT', '/ai-connections/tasks', { tasks }),
  deleteAiConnection: async (connectionId) => {
    await request('DELETE', `/ai-connections/${id(connectionId)}`);
  },
  assistantTurn: (connectionId, input) => request('POST', `/ai-connections/${id(connectionId)}/chat`, input),
  testAiConnection: (connectionId) => request('POST', `/ai-connections/${id(connectionId)}/test`),
  listAiModels: (input) => request('POST', '/ai-connections/models', { ...input, id: input.id ?? '' }),

  saveApiConnection: (connectionId, input) =>
    connectionId
      ? request('PUT', `/api-connections/${id(connectionId)}`, input)
      : request('POST', '/api-connections', input),
  deleteApiConnection: async (connectionId) => {
    await request('DELETE', `/api-connections/${id(connectionId)}`);
  },
  saveApiEndpoint: async (connectionId, endpointId, input) => {
    await changeEndpoints(connectionId, (current) => ({ endpoints: withEndpoint(current.endpoints, endpointId, input, serverId), result: undefined }));
  },
  deleteApiEndpoint: async (connectionId, endpointId) => {
    await changeEndpoints(connectionId, (current) => ({ endpoints: withoutEndpoint(current.endpoints, endpointId), result: undefined }));
  },
  detectApiEndpoints: async (connectionId, source, addedBy) => {
    let document: string;
    let url: string | null = null;
    if ('url' in source) {
      // El servidor busca el documento: el navegador no puede pedirlo a otro sitio.
      const found = await request<{ url: string; document: string }>('POST', `/api-connections/${id(connectionId)}/openapi`, { url: source.url });
      document = found.document;
      url = found.url;
    } else {
      document = source.document;
    }
    const result = await changeEndpoints(connectionId, (current) => {
      const found = withDetectedEndpoints(current.endpoints, document, serverId, { baseUrl: current.baseUrl, documentUrl: url ?? undefined }, addedBy);
      return { endpoints: found.endpoints, result: found };
    });
    return { detected: result.detected, skipped: result.skipped, url };
  },

  createBot: (input) => request('POST', '/bots', input),
  updateBot: async (botId, changes) => {
    await request('PUT', `/bots/${id(botId)}`, changes);
  },
  saveBotConnection: async (botId, input) => {
    await request('PUT', `/bots/${id(botId)}/connection`, input);
  },
  testBotConnection: async (botId) => {
    await request('POST', `/bots/${id(botId)}/connection/test`);
  },
  setBotStatus: async (botId, status) => {
    await request('PUT', `/bots/${id(botId)}/status`, { status });
  },
  deleteBot: async (botId) => {
    await request('DELETE', `/bots/${id(botId)}`);
  },

  createTemplate: unavailable,
  updateTemplate: unavailable,
  deleteTemplate: unavailable,
  syncTemplates: unavailable,

  assignConversation: async (conversationId, assigneeId) => {
    await request('PUT', `/conversations/${id(conversationId)}/assignee`, { assignee: assigneeId });
  },
  takeOverConversation: async (conversationId) => {
    await request('POST', `/conversations/${id(conversationId)}/take-over`);
  },
  handBackConversation: async (conversationId) => {
    await request('POST', `/conversations/${id(conversationId)}/hand-back`);
  },
  reply: (conversationId, body) => request('POST', `/conversations/${id(conversationId)}/messages`, { body }),
  deleteConversation: async (conversationId) => {
    await request('DELETE', `/conversations/${id(conversationId)}`);
  },
};
