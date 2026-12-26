// Única puerta de las pantallas hacia el backend. Con VITE_API_MODE=real usa los
// servicios de Botear (realApi.ts); si no, el backend simulado del navegador.
import type { DetectResult, OpenApiSource } from './apiEndpoints';
import type { FlowImport } from './flowFile';
import { REAL_API } from './config';
import { backend } from './mock/backend';
import { ApiError } from './errors';
import type { AuthorizeInfo, AuthorizeRequest, ConnectedApp } from './oauth';
import { auth as realAuth, realApi } from './realApi';
import type {
  AiConnection,
  AiConnectionInput,
  AiModel,
  AiModelsInput,
  AiTasks,
  ApiConnection,
  ApiEndpoint,
  ApiTestMode,
  ApiToken,
  AssistantMessage,
  AssistantTurn,
  Bot,
  Conversation,
  Flow,
  FlowAssistantMessage,
  FlowAssistantResult,
  FlowDefinition,
  MessageTemplate,
  Organization,
  ServiceId,
  SimulationResult,
  SimulationState,
  Snapshot,
  TemplateContent,
} from './types';

export { ApiError } from './errors';

const LATENCY_MS = 60;

export function call<T>(run: () => T): Promise<T> {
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

/** En la demo no hay autenticación: se entra como una persona de ejemplo. */
export const DEFAULT_DEMO_USER = 'u-ana';
const DEMO_USER_KEY = 'botear-demo-user';

function savedDemoUser(): string {
  try {
    return localStorage.getItem(DEMO_USER_KEY) ?? DEFAULT_DEMO_USER;
  } catch {
    return DEFAULT_DEMO_USER;
  }
}

let userId = savedDemoUser();
export const demoUser = (): string => userId;
/** Con quién se navega la demo. Lo usan las ediciones que tienen más de una persona. */
export const setDemoUser = (id: string) => {
  userId = id;
  try {
    localStorage.setItem(DEMO_USER_KEY, id);
  } catch {
    // La preferencia solo dura mientras la página esté abierta.
  }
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
  /** GET /api/me/tokens. Tokens personales para el servidor MCP; nunca traen el valor. */
  listTokens: (): Promise<{ tokens: ApiToken[] }> => call(() => backend.listTokens(userId)),
  /** POST /api/me/tokens. El valor se ve solo en esta respuesta. */
  createToken: (input: { name: string; expiresInDays: number }): Promise<{ token: ApiToken; value: string }> =>
    call(() => backend.createToken(userId, input)),
  /** DELETE /api/me/tokens/:id */
  deleteToken: (tokenId: string) => call(() => backend.deleteToken(userId, tokenId)),

  /** POST /api/flows */
  createFlow: (name: string): Promise<Flow> => call(() => backend.createFlow(userId, name)),
  /** PUT /api/flows/:id. Con `version` (el updatedAt que se leyó), si el flujo cambió desde
   *  entonces no se guarda y falla con 'conflict'. */
  saveFlow: (flowId: string, changes: { name: string; definition: FlowDefinition; version?: number }): Promise<Flow> =>
    call(() => backend.saveFlow(userId, flowId, changes)),
  /** POST /api/flows/:id/duplicate */
  duplicateFlow: (flowId: string): Promise<Flow> => call(() => backend.duplicateFlow(userId, flowId)),
  /** POST /api/flows/import. Crea un flujo nuevo con lo que trae un archivo exportado. */
  importFlow: (input: FlowImport): Promise<{ flow: Flow; clearedConnections: number }> =>
    call(() => backend.importFlow(userId, input)),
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
    /** La conexión de los pasos de IA nuevos, si no es la que arma el flujo. */
    repliesConnectionId?: string,
  ): Promise<FlowAssistantResult> => call(() => backend.flowAssistant(userId, connectionId, messages, definition, repliesConnectionId)),

  /** POST /api/ai-connections/:id/chat. Un turno del asistente de la barra lateral, con herramientas. */
  assistantTurn: (
    connectionId: string,
    input: { system: string; messages: AssistantMessage[]; tools: { name: string; description: string; parameters: Record<string, unknown> }[] },
  ): Promise<AssistantTurn> => call(() => backend.assistantTurn(userId, connectionId, input.messages)),

  /** POST /api/ai-connections o PUT /api/ai-connections/:id */
  saveAiConnection: (connectionId: string | null, input: AiConnectionInput): Promise<AiConnection> =>
    call(() => backend.saveAiConnection(userId, connectionId, input)),
  /** PUT /api/ai-connections/tasks. Qué conexión hace cada tarea. */
  saveAiTasks: (tasks: AiTasks): Promise<{ tasks: AiTasks }> => call(() => backend.saveAiTasks(userId, tasks)),
  /** DELETE /api/ai-connections/:id */
  deleteAiConnection: (connectionId: string) => call(() => backend.deleteAiConnection(userId, connectionId)),
  /** POST /api/ai-connections/models. Los modelos que ofrece el proveedor con esa URL y esa clave. */
  listAiModels: (input: AiModelsInput): Promise<{ models: AiModel[] }> => call(() => backend.listAiModels(userId, input)),
  /** POST /api/ai-connections/test. Lo mismo con los datos del formulario, sin guardarlos. */
  testAiDraft: (connectionId: string | null, input: AiConnectionInput): Promise<{ reply: string }> =>
    call(() => backend.testAiDraft(userId, connectionId, input)),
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
    input: { method: ApiEndpoint['method']; path: string; description: string; responseExample: string; addedBy?: string },
  ) => call(() => backend.saveApiEndpoint(userId, connectionId, endpointId, input)),
  /** DELETE /api/api-connections/:id/endpoints/:endpointId */
  deleteApiEndpoint: (connectionId: string, endpointId: string) =>
    call(() => backend.deleteApiEndpoint(userId, connectionId, endpointId)),
  /** POST /api/api-connections/:id/openapi busca el documento; la lista se guarda con PUT .../endpoints */
  detectApiEndpoints: (connectionId: string, source: OpenApiSource, addedBy?: string): Promise<DetectResult> =>
    call(() => backend.detectApiEndpoints(userId, connectionId, source, addedBy)),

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

/** GET /api/setup. */
export interface SetupStatus {
  needsSetup: boolean;
  mode: string;
  /** Si cualquiera puede crear una cuenta. La edición local no tiene registro. */
  signup?: boolean;
}

export interface SetupInput {
  name: string;
  email: string;
  password: string;
  organization: string;
  timeZone: string;
}

const noServer = (): never => {
  throw new ApiError('invalid', 'Connecting apps needs a Botear server. The demo has none.');
};

/** Cuenta, sesión y apps conectadas. En la demo no hay: siempre se entra. */
export const auth = REAL_API
  ? realAuth
  : {
      status: async (): Promise<SetupStatus> => ({ needsSetup: false, mode: 'demo', signup: false }),
      setup: async (_input: SetupInput) => undefined,
      login: async (_email: string, _password: string) => undefined,
      logout: async () => undefined,
      checkAuthorization: async (_input: AuthorizeRequest): Promise<AuthorizeInfo> => noServer(),
      approveAuthorization: async (_input: AuthorizeRequest & { orgId: string }): Promise<{ redirectTo: string }> => noServer(),
      denyAuthorization: async (_input: AuthorizeRequest): Promise<{ redirectTo: string }> => noServer(),
      connectedApps: async (): Promise<{ apps: ConnectedApp[]; available: boolean }> => ({ apps: [], available: false }),
      disconnectApp: async (_appId: string): Promise<void> => noServer(),
    };

/** En el producto real, los problemas los devuelve `POST /api/flows/validate`. */
export { validateFlow, MAX_INSTRUCTIONS_LENGTH, MAX_KNOWLEDGE_LENGTH, MAX_MESSAGE_LENGTH } from './mock/engine';
export { DEMO_OPENAPI } from './mock/seed';
