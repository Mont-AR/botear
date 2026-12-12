// Única puerta de las pantallas hacia el backend. Con VITE_API_MODE=real usa los
// servicios de Botear (realApi.ts); si no, el backend simulado del navegador.
import { REAL_API } from './config';
import { backend } from './mock/backend';
import { auth as realAuth, realApi } from './realApi';
import type {
  AiConnection,
  AiConnectionInput,
  ApiConnection,
  ApiEndpoint,
  ApiTestMode,
  Bot,
  Conversation,
  Flow,
  FlowAssistantMessage,
  FlowAssistantResult,
  FlowDefinition,
  MessageTemplate,
  Organization,
  Role,
  RoleAccess,
  ServiceId,
  SimulationResult,
  SimulationState,
  Snapshot,
  TemplateContent,
} from './types';

export { ApiError } from './errors';

const LATENCY_MS = 60;

function call<T>(run: () => T): Promise<T> {
  return new Promise((resolve, reject) => {
    setTimeout(() => {
      try {
        // Copia para que las pantallas no compartan objetos con el backend.
        const result = run();
        resolve(result === undefined ? result : structuredClone(result));
      } catch (error) {
        reject(error);
      }
    }, LATENCY_MS);
  });
}

/** En la demo no hay autenticación: se elige con qué usuario navegar. */
let userId = 'u-ana';
export const setDemoUser = (id: string) => {
  userId = id;
};

const mockApi = {
  demo: {
    reset: () => call(() => backend.reset()),
    inbound: (conversationId: string, body: string) => call(() => backend.simulateInbound(conversationId, body)),
    newContact: (botId: string): Promise<Conversation> => call(() => backend.simulateNewContact(botId)),
    reviewTemplate: (templateId: string, approved: boolean) => call(() => backend.simulateTemplateReview(templateId, approved)),
  },

  /** GET /api/snapshot */
  snapshot: (): Promise<Snapshot> => call(() => backend.snapshot(userId)),

  /** PUT /api/organization */
  updateOrganization: (changes: Organization) => call(() => backend.updateOrganization(userId, changes)),
  /** POST /api/members */
  addMember: (input: { name: string; email: string; role: string | null }) =>
    call(() => backend.addMember(userId, input)),
  /** DELETE /api/members/:id */
  removeMember: (memberId: string) => call(() => backend.removeMember(userId, memberId)),
  /** PUT /api/members/:id/role */
  setMemberRole: (memberId: string, role: string | null) => call(() => backend.setMemberRole(userId, memberId, role)),
  /** POST /api/roles */
  createRole: (input: { name: string; description: string }): Promise<Role> => call(() => backend.createRole(userId, input)),
  /** PUT /api/roles/:id */
  updateRole: (roleId: string, input: { name: string; description: string }) => call(() => backend.updateRole(userId, roleId, input)),
  /** DELETE /api/roles/:id */
  deleteRole: (roleId: string) => call(() => backend.deleteRole(userId, roleId)),
  /** PUT /api/roles/access */
  saveRoleAccess: (changes: Record<string, Partial<RoleAccess>>) => call(() => backend.saveRoleAccess(userId, changes)),

  /** POST /api/flows */
  createFlow: (name: string): Promise<Flow> => call(() => backend.createFlow(userId, name)),
  /** PUT /api/flows/:id */
  saveFlow: (flowId: string, changes: { name: string; definition: FlowDefinition }): Promise<Flow> =>
    call(() => backend.saveFlow(userId, flowId, changes)),
  /** POST /api/flows/:id/duplicate */
  duplicateFlow: (flowId: string): Promise<Flow> => call(() => backend.duplicateFlow(userId, flowId)),
  /** DELETE /api/flows/:id */
  deleteFlow: (flowId: string) => call(() => backend.deleteFlow(userId, flowId)),
  /** POST /api/flows/simulate. Sin estado en el servidor ni conexión con servicios. */
  simulate: (definition: FlowDefinition, state: SimulationState, input: string, apiMode: ApiTestMode): Promise<SimulationResult> =>
    call(() => backend.simulate(definition, state, input, apiMode)),

  /** POST /api/flows/assistant. La IA arma o cambia un borrador; no guarda nada. */
  flowAssistant: (
    connectionId: string,
    messages: FlowAssistantMessage[],
    definition: FlowDefinition | null,
  ): Promise<FlowAssistantResult> => call(() => backend.flowAssistant(userId, connectionId, messages, definition)),

  /** POST /api/ai-connections o PUT /api/ai-connections/:id */
  saveAiConnection: (connectionId: string | null, input: AiConnectionInput): Promise<AiConnection> =>
    call(() => backend.saveAiConnection(userId, connectionId, input)),
  /** DELETE /api/ai-connections/:id */
  deleteAiConnection: (connectionId: string) => call(() => backend.deleteAiConnection(userId, connectionId)),
  /** POST /api/ai-connections/:id/test. Pide una respuesta corta al proveedor. */
  testAiConnection: (connectionId: string): Promise<{ reply: string }> => call(() => backend.testAiConnection(userId, connectionId)),

  /** POST /api/api-connections o PUT /api/api-connections/:id */
  saveApiConnection: (
    connectionId: string | null,
    input: { name: string; baseUrl: string; authHeader: string; secret: string },
  ): Promise<ApiConnection> => call(() => backend.saveApiConnection(userId, connectionId, input)),
  /** DELETE /api/api-connections/:id */
  deleteApiConnection: (connectionId: string) => call(() => backend.deleteApiConnection(userId, connectionId)),

  /** POST /api/api-connections/:id/endpoints o PUT /api/api-connections/:id/endpoints/:endpointId */
  saveApiEndpoint: (
    connectionId: string,
    endpointId: string | null,
    input: { method: ApiEndpoint['method']; path: string; description: string; responseExample: string },
  ) => call(() => backend.saveApiEndpoint(userId, connectionId, endpointId, input)),
  /** DELETE /api/api-connections/:id/endpoints/:endpointId */
  deleteApiEndpoint: (connectionId: string, endpointId: string) =>
    call(() => backend.deleteApiEndpoint(userId, connectionId, endpointId)),
  /** POST /api/api-connections/:id/endpoints/detect */
  detectApiEndpoints: (connectionId: string, document: string) =>
    call(() => backend.detectApiEndpoints(userId, connectionId, document)),

  /** POST /api/bots */
  createBot: (input: { name: string; flowId: string; service: ServiceId }): Promise<Bot> =>
    call(() => backend.createBot(userId, input)),
  /** PUT /api/bots/:id */
  updateBot: (botId: string, changes: { name: string; flowId: string }) =>
    call(() => backend.updateBot(userId, botId, changes)),
  /** PUT /api/bots/:id/connection */
  saveBotConnection: (botId: string, input: { values: Record<string, string>; secrets: Record<string, string> }) =>
    call(() => backend.saveBotConnection(userId, botId, input)),
  /** POST /api/bots/:id/connection/test */
  testBotConnection: (botId: string) => call(() => backend.testBotConnection(userId, botId)),
  /** PUT /api/bots/:id/status */
  setBotStatus: (botId: string, status: Bot['status']) => call(() => backend.setBotStatus(userId, botId, status)),
  /** DELETE /api/bots/:id */
  deleteBot: (botId: string) => call(() => backend.deleteBot(userId, botId)),

  /** POST /api/bots/:id/templates */
  createTemplate: (botId: string, input: TemplateContent & { name: string; language: string }): Promise<MessageTemplate> =>
    call(() => backend.createTemplate(userId, botId, input)),
  /** PUT /api/templates/:id */
  updateTemplate: (templateId: string, input: TemplateContent) => call(() => backend.updateTemplate(userId, templateId, input)),
  /** DELETE /api/templates/:id */
  deleteTemplate: (templateId: string) => call(() => backend.deleteTemplate(userId, templateId)),
  /** POST /api/bots/:id/templates/sync */
  syncTemplates: (botId: string) => call(() => backend.syncTemplates(userId, botId)),

  /** PUT /api/conversations/:id/assignee */
  assignConversation: (conversationId: string, assigneeId: string | null) =>
    call(() => backend.assignConversation(userId, conversationId, assigneeId)),
  /** POST /api/conversations/:id/take-over */
  takeOverConversation: (conversationId: string) => call(() => backend.takeOverConversation(userId, conversationId)),
  /** POST /api/conversations/:id/hand-back */
  handBackConversation: (conversationId: string) => call(() => backend.handBackConversation(userId, conversationId)),
  /** POST /api/conversations/:id/messages */
  reply: (conversationId: string, body: string) => call(() => backend.reply(userId, conversationId, body)),
  /** DELETE /api/conversations/:id */
  deleteConversation: (conversationId: string) => call(() => backend.deleteConversation(userId, conversationId)),
};

export type Api = typeof mockApi;

export const api: Api = REAL_API ? realApi : mockApi;

export interface SetupInput {
  name: string;
  email: string;
  password: string;
  organization: string;
  timeZone: string;
}

/** Cuenta y sesión. En la demo no hay: siempre se entra. */
export const auth = REAL_API
  ? realAuth
  : {
      status: async () => ({ needsSetup: false, mode: 'demo' }),
      setup: async (_input: SetupInput) => undefined,
      login: async (_email: string, _password: string) => undefined,
      logout: async () => undefined,
    };

/** En el producto real, los problemas los devuelve `POST /api/flows/validate`. */
export { validateFlow, MAX_INSTRUCTIONS_LENGTH, MAX_KNOWLEDGE_LENGTH, MAX_MESSAGE_LENGTH } from './mock/engine';
export { DEMO_OPENAPI } from './mock/seed';
