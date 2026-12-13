// API real: los servicios de Botear a través del gateway (`/api`). La sesión va en una
// cookie HttpOnly que pone el gateway; el JavaScript nunca ve el token.
import type { Api, SetupInput } from './api';
import { withDetectedEndpoints, withEndpoint, withoutEndpoint } from './apiEndpoints';
import { ApiError } from './errors';
import type { AiConnection, ApiConnection, ApiEndpoint, Bot, Conversation, Flow, Message, Settings, Snapshot, User } from './types';

const BASE = '/api';

type ErrorCode = ApiError['code'];
const CODES: ErrorCode[] = ['forbidden', 'not_found', 'invalid', 'conflict', 'unauthorized', 'unavailable'];

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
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

const saveEndpoints = (connectionId: string, endpoints: ApiEndpoint[]) =>
  request<ApiConnection>('PUT', `/api-connections/${id(connectionId)}/endpoints`, { endpoints });

export const auth = {
  status: () => request<{ needsSetup: boolean; mode: string }>('GET', '/setup'),
  setup: async (input: SetupInput) => {
    await request('POST', '/setup', input);
  },
  login: async (email: string, password: string) => {
    await request('POST', '/login', { email, password });
  },
  logout: async () => {
    await request('POST', '/logout');
  },
};

async function snapshot(): Promise<Snapshot> {
  const [me, flows, bots, inbox, apis, ais] = await Promise.all([
    request<{ user: User; settings: Settings }>('GET', '/me'),
    request<{ flows: Flow[]; examples: Flow[] }>('GET', '/flows'),
    request<{ bots: Bot[] }>('GET', '/bots'),
    request<{ conversations: Conversation[]; messages: Message[] }>('GET', '/conversations'),
    request<{ connections: ApiConnection[] }>('GET', '/api-connections'),
    request<{ connections: AiConnection[] }>('GET', '/ai-connections'),
  ]);
  const user: User = { id: me.user.id, name: me.user.name, email: me.user.email };
  return {
    user,
    settings: me.settings,
    examples: flows.examples,
    flows: flows.flows,
    flowOptions: flows.flows.map((flow) => ({ id: flow.id, name: flow.name })),
    bots: bots.bots,
    conversations: inbox.conversations,
    // La única persona que responde es quien instaló Botear.
    messages: inbox.messages.map((message) =>
      message.author.kind === 'human' ? { ...message, author: { ...message.author, name: user.name } } : message,
    ),
    apiConnections: apis.connections,
    aiConnections: ais.connections,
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

  updateSettings: async (changes) => {
    await request('PUT', '/settings', changes);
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
  flowAssistant: (connectionId, messages, definition) =>
    request('POST', '/flows/assistant', { connectionId, messages, definition }),

  saveAiConnection: (connectionId, input) =>
    connectionId
      ? request('PUT', `/ai-connections/${id(connectionId)}`, input)
      : request('POST', '/ai-connections', input),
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
    const current = await connection(connectionId);
    await saveEndpoints(connectionId, withEndpoint(current.endpoints, endpointId, input, serverId));
  },
  deleteApiEndpoint: async (connectionId, endpointId) => {
    const current = await connection(connectionId);
    await saveEndpoints(connectionId, withoutEndpoint(current.endpoints, endpointId));
  },
  detectApiEndpoints: async (connectionId, source) => {
    const current = await connection(connectionId);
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
    const result = withDetectedEndpoints(current.endpoints, document, serverId, { baseUrl: current.baseUrl, documentUrl: url ?? undefined });
    await saveEndpoints(connectionId, result.endpoints);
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
