// API real: los servicios de Botear a través del gateway (`/api`). La sesión va en una
// cookie HttpOnly que pone el gateway; el JavaScript nunca ve el token.
import type { Api, SetupInput } from './api';
import { ApiError } from './mock/backend';
import { OWNER_ROLE } from './types';
import type { Bot, Conversation, Flow, Message, Organization, Snapshot, User } from './types';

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

interface ServerUser {
  id: string;
  name: string;
  email: string;
  role: string | null;
}

const toUser = (user: ServerUser): User => ({ ...user, role: user.role === 'owner' ? OWNER_ROLE : user.role });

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
  const [me, team, flows, bots, inbox] = await Promise.all([
    request<{ user: ServerUser; organization: Organization }>('GET', '/me'),
    request<{ members: ServerUser[] }>('GET', '/members'),
    request<{ flows: Flow[]; examples: Flow[] }>('GET', '/flows'),
    request<{ bots: Bot[] }>('GET', '/bots'),
    request<{ conversations: Conversation[]; messages: Message[] }>('GET', '/conversations'),
  ]);
  const members = team.members.map(toUser);
  const names = new Map(members.map((member) => [member.id, member.name]));
  return {
    user: toUser(me.user),
    organization: me.organization,
    roles: [],
    members,
    examples: flows.examples,
    flows: flows.flows,
    flowOptions: flows.flows.map((flow) => ({ id: flow.id, name: flow.name })),
    bots: bots.bots,
    conversations: inbox.conversations,
    messages: inbox.messages.map((message) =>
      message.author.kind === 'human'
        ? { ...message, author: { ...message.author, name: names.get(message.author.userId) ?? 'Team member' } }
        : message,
    ),
    apiConnections: [],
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
  addMember: unavailable,
  removeMember: unavailable,
  setMemberRole: unavailable,
  createRole: unavailable,
  updateRole: unavailable,
  deleteRole: unavailable,
  saveRoleAccess: unavailable,

  createFlow: (name) => request('POST', '/flows', { name }),
  saveFlow: (flowId, changes) => request('PUT', `/flows/${id(flowId)}`, changes),
  duplicateFlow: (flowId) => request('POST', `/flows/${id(flowId)}/duplicate`),
  deleteFlow: async (flowId) => {
    await request('DELETE', `/flows/${id(flowId)}`);
  },
  simulate: (definition, state, input, apiMode) => request('POST', '/flows/simulate', { definition, state, input, apiMode }),

  saveApiConnection: unavailable,
  deleteApiConnection: unavailable,
  saveApiEndpoint: unavailable,
  deleteApiEndpoint: unavailable,
  detectApiEndpoints: unavailable,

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

  assignConversation: unavailable,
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
