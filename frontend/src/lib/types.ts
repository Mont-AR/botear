// Contrato de datos entre el frontend y la API.

export const RESOURCES = ['flows', 'bots', 'conversations'] as const;
export const ACTIONS = ['view', 'create', 'edit', 'delete'] as const;

export type Resource = (typeof RESOURCES)[number];
export type Action = (typeof ACTIONS)[number];
export type Permission = `${Resource}.${Action}`;

export const ALL_PERMISSIONS: Permission[] = RESOURCES.flatMap((resource) =>
  ACTIONS.map((action) => `${resource}.${action}` as const),
);

/** El dueño es fijo: tiene todos los permisos en todos los bots, así que no se configura. */
export const OWNER_ROLE = 'owner';

/** Qué puede hacer un rol. */
export interface RoleAccess {
  /** Los que valen para toda la organización: flujos y bots. */
  permissions: Permission[];
  /** Sobre conversaciones, en cualquier bot sin permisos propios. Incluye a los que se creen después. */
  conversationDefault: Permission[];
  /** Sobre conversaciones, propios de cada bot. Reemplazan a `conversationDefault` en ese bot. */
  conversationOverrides: Record<string, Permission[]>;
}

/** Los permisos los define la app; los roles los crea el dueño. */
export interface Role extends RoleAccess {
  id: string;
  name: string;
  description: string;
}

export interface User {
  id: string;
  name: string;
  email: string;
  /** `OWNER_ROLE` o el id de un rol. `null` indica que todavía no tiene: no tiene permisos. */
  role: string | null;
}

/** Los datos de la organización de la persona. En local hay una sola. */
export interface Organization {
  name: string;
  /** Zona horaria IANA con la que se muestran las fechas. */
  timeZone: string;
}

export interface FlowOption {
  label: string;
  next: string | null;
  /** Lo que se guarda al elegirla, si difiere del texto. Por ejemplo, `rent` para "I want to rent". */
  value?: string;
}

/** Envía un mensaje y espera: una opción, un texto libre, un asesor, o nada si es el final. */
export interface MessageNode {
  kind?: 'message';
  message: string;
  options: FlowOption[];
  /** Variable donde se guarda la respuesta del contacto. */
  saveAs?: string;
  /** Si existe, acepta cualquier texto en lugar de opciones. */
  freeText?: { next: string | null };
  /** Después del mensaje, la conversación queda esperando a un asesor. */
  handoff?: boolean;
  /** Posición en el editor. No afecta la ejecución del flujo. */
  position: { x: number; y: number };
}

/** Consulta una API externa y sigue por una salida según el resultado. No le escribe al contacto. */
export interface ApiNode {
  kind: 'api';
  connectionId: string;
  method: 'GET' | 'POST';
  /** Relativa a la URL de la conexión. Admite `{{variables}}`, que se codifican. */
  path: string;
  body: string;
  /** Variable con la respuesta: `{{saveAs.campo}}`, `{{saveAs.list}}` y `{{saveAs.count}}`. */
  saveAs: string;
  /** Ruta de la lista dentro de la respuesta; `.` si la respuesta es la lista. Vacío si no hay lista. */
  listPath: string;
  /** Cómo se muestra cada elemento de la lista. */
  itemTemplate: string;
  maxItems: number;
  /** Respuesta de ejemplo para el chat de prueba, que nunca llama a la API. */
  sampleResponse: string;
  onSuccess: string | null;
  onEmpty: string | null;
  onError: string | null;
  position: { x: number; y: number };
}

/**
 * Conversa con un modelo de IA. Al llegar envía `message` con sus salidas; después, cada
 * mensaje del contacto va al modelo, que responde con la información del paso y del flujo,
 * hasta que el contacto (o el modelo, si se lo piden con otras palabras) elige una salida.
 */
export interface AiNode {
  kind: 'ai';
  connectionId: string;
  message: string;
  /** Indicaciones del dueño para el modelo: tono, qué hacer y qué no. */
  instructions: string;
  /** Información del negocio con la que responde. */
  knowledge: string;
  options: FlowOption[];
  /** Si el modelo no responde. */
  onError: string | null;
  position: { x: number; y: number };
  saveAs?: undefined;
}

/**
 * Vuelve al inicio del flujo y envía otra vez el mensaje del inicio. No tiene salidas.
 * Con `start` conserva lo que el contacto ya respondió; con `restart` lo borra y empieza de cero.
 */
export interface GotoNode {
  kind: 'goto';
  mode: 'start' | 'restart';
  /** Se envía antes del inicio si no está vacío. Admite `{{variables}}`. */
  message: string;
  position: { x: number; y: number };
  saveAs?: undefined;
}

export type FlowNode = MessageNode | ApiNode | AiNode | GotoNode;

export interface FlowDefinition {
  start: string;
  nodes: Record<string, FlowNode>;
}

export interface Flow {
  id: string;
  /** Los flujos de ejemplo son de solo lectura. */
  isExample: boolean;
  name: string;
  description: string;
  definition: FlowDefinition;
  createdBy: string | null;
  updatedAt: number;
}

export interface FlowIssue {
  nodeId: string | null;
  message: string;
}

/** Un mensaje de la charla para crear un flujo con la IA. */
export interface FlowAssistantMessage {
  role: 'user' | 'assistant';
  content: string;
}

/** Respuesta de la IA: el borrador ya validado, que todavía no se guardó. */
export interface FlowAssistantResult {
  reply: string;
  name: string;
  definition: FlowDefinition | null;
  issues: FlowIssue[];
}

export type BotStatus = 'active' | 'paused';
/** Los datos de cada servicio están en `services.ts`. */
export type ServiceId = 'whatsapp' | 'telegram';

/** Forma de una respuesta. Se guarda la forma, nunca los datos del ejemplo. */
export type ApiSchema =
  | { type: 'string' | 'number' | 'boolean' | 'null' | 'unknown' }
  | { type: 'object'; fields: { name: string; schema: ApiSchema }[] }
  | { type: 'array'; items: ApiSchema };

export interface ApiEndpoint {
  id: string;
  method: 'GET' | 'POST';
  path: string;
  description: string;
  /** `detected` sale de un documento OpenAPI; `manual` lo cargó el usuario. */
  source: 'detected' | 'manual';
  /** La IA que lo agregó, con su modelo. Sin dato: una persona. */
  addedBy?: string;
  /** `null` si no se sabe qué devuelve. */
  response: ApiSchema | null;
}

/** API externa que usan los flujos. La administra el dueño; el secreto nunca se devuelve. */
export interface ApiConnection {
  id: string;
  name: string;
  baseUrl: string;
  /** Encabezado donde va el secreto, por ejemplo `Authorization`. */
  authHeader: string;
  secretSet: boolean;
  endpoints: ApiEndpoint[];
  /** Cambia con la lista de endpoints. La pone el servidor. */
  endpointsVersion?: string;
}

export type AiProviderId = 'anthropic' | 'openai' | 'deepseek' | 'gemini' | 'groq' | 'openrouter' | 'opencode' | 'lmstudio';

export interface AiProvider {
  id: AiProviderId;
  name: string;
  /** URL que se usa si la conexión no trae otra. Vacía: hay que cargarla. */
  defaultUrl: string;
  keyRequired: boolean;
  modelPlaceholder: string;
}

/** Lo que puede hacer una conexión de IA. */
export type AiTask = 'assistant' | 'flows' | 'setup' | 'replies';
/** Id de la conexión de cada tarea. Vacío: sin elegir (ver `aiTasks.ts`). */
export type AiTasks = Record<AiTask, string>;

/** Igual que en el servicio ai (`services/ai/app/providers.go`). */
export const AI_PROVIDERS: AiProvider[] = [
  { id: 'anthropic', name: 'Claude (Anthropic)', defaultUrl: 'https://api.anthropic.com', keyRequired: true, modelPlaceholder: 'claude-opus-5-5' },
  { id: 'openai', name: 'ChatGPT (OpenAI)', defaultUrl: 'https://api.openai.com/v1', keyRequired: true, modelPlaceholder: 'Model name from your OpenAI account' },
  { id: 'deepseek', name: 'DeepSeek', defaultUrl: 'https://api.deepseek.com', keyRequired: true, modelPlaceholder: 'deepseek-chat' },
  { id: 'gemini', name: 'Gemini (Google)', defaultUrl: 'https://generativelanguage.googleapis.com/v1beta/openai', keyRequired: true, modelPlaceholder: 'Model name from Google AI Studio' },
  { id: 'groq', name: 'Groq', defaultUrl: 'https://api.groq.com/openai/v1', keyRequired: true, modelPlaceholder: 'openai/gpt-oss-120b' },
  { id: 'openrouter', name: 'OpenRouter', defaultUrl: 'https://openrouter.ai/api/v1', keyRequired: true, modelPlaceholder: 'provider/model, as OpenRouter shows it' },
  { id: 'opencode', name: 'OpenCode', defaultUrl: 'https://opencode.ai/inference', keyRequired: true, modelPlaceholder: 'glm-5.3' },
  { id: 'lmstudio', name: 'LM Studio (local)', defaultUrl: '', keyRequired: false, modelPlaceholder: 'Model identifier shown in LM Studio' },
];

/** Proveedor de IA que usan los flujos. La administra el dueño; la clave nunca se devuelve. */
export interface AiConnection {
  id: string;
  name: string;
  provider: AiProviderId;
  model: string;
  baseUrl: string;
  secretSet: boolean;
  /** Máximo de tokens por respuesta, pensamiento incluido. 0: Botear elige según el uso. */
  maxTokens: number;
  /** Solo Claude. Vacío: lo que haga el modelo. */
  thinking: AiThinking;
  /** Vacío: el esfuerzo del modelo. */
  effort: AiEffort;
}

/** `adaptive` y `enabled` son pensar (según lo que admita el modelo); `off`, no pensar. */
export type AiThinking = '' | 'adaptive' | 'enabled' | 'off';
export type AiEffort = '' | 'low' | 'medium' | 'high' | 'xhigh' | 'max';

export interface AiConnectionInput {
  name: string;
  provider: AiProviderId;
  model: string;
  baseUrl: string;
  secret: string;
  /** Opciones avanzadas. Si faltan, quedan en lo que decidan Botear o el modelo. */
  maxTokens?: number;
  thinking?: AiThinking;
  effort?: AiEffort;
}

/** Modelo que ofrece el proveedor, con las opciones avanzadas que admite. */
export interface AiModel {
  id: string;
  name: string;
  /** Lo más que puede responder, si el proveedor lo informa. */
  maxTokens?: number;
  /** Modos de pensamiento que se pueden elegir además del del modelo. */
  thinking: Exclude<AiThinking, ''>[];
  /** Niveles de esfuerzo que acepta, de menor a mayor. */
  efforts: Exclude<AiEffort, ''>[];
}

/** Para pedir los modelos: lo que está cargado en el formulario. Sin clave, se usa la guardada en la conexión `id`. */
export interface AiModelsInput {
  id: string | null;
  provider: AiProviderId;
  baseUrl: string;
  secret: string;
}

export const TEMPLATE_CATEGORIES = ['utility', 'marketing'] as const;
export type TemplateCategory = (typeof TEMPLATE_CATEGORIES)[number];
export type TemplateStatus = 'pending' | 'approved' | 'rejected' | 'paused';

export interface TemplateButton {
  type: 'quick_reply' | 'url';
  text: string;
  url?: string;
}

export interface TemplateContent {
  category: TemplateCategory;
  header: string;
  body: string;
  footer: string;
  /** Valor de ejemplo de cada variable, por número. Meta los exige para revisar. */
  samples: Record<string, string>;
  buttons: TemplateButton[];
}

/** Pertenece a la cuenta del servicio (el WABA), no al bot: los bots de una misma cuenta la comparten. */
export interface MessageTemplate extends TemplateContent {
  id: string;
  accountId: string;
  name: string;
  language: string;
  status: TemplateStatus;
  rejectedReason: string | null;
  updatedAt: number;
}

export interface BotConnection {
  /** Lo que carga el usuario, por campo del servicio. */
  values: Record<string, string>;
  /** Dónde lo encuentran sus contactos, por ejemplo el teléfono. Lo informa el servicio al probar la conexión. */
  address: string | null;
  /** Lo genera Botear al crear el bot, y se copia en el servicio al configurar el webhook. */
  webhookToken: string;
  /** URL pública del webhook. Vacía o ausente si la instalación no tiene una. Solo con la API real. */
  webhookUrl?: string;
  /** Qué secretos están cargados. La API nunca devuelve su valor. */
  secretsSet: string[];
  status: 'not_configured' | 'untested' | 'connected';
  /** Cómo llegan los mensajes después de probar la conexión. Solo con la API real. */
  mode?: 'webhook' | 'polling' | null;
}

export interface Bot {
  id: string;
  name: string;
  service: ServiceId;
  flowId: string;
  status: BotStatus;
  connection: BotConnection;
}

/** Quién atiende: el bot, nadie todavía (el contacto pidió un asesor) o un asesor. */
export type ConversationHandler = 'bot' | 'waiting' | 'agent';

export interface Conversation {
  id: string;
  botId: string;
  contactName: string;
  contact: string;
  currentNode: string | null;
  /** Lo guardado por el flujo: respuestas del contacto y resultados de APIs. */
  variables: Record<string, unknown>;
  handledBy: ConversationHandler;
  /** Asesor asignado. Puede haberlo mientras atiende el bot. */
  assignedTo: string | null;
  lastInboundAt: number | null;
}

export type MessageAuthor =
  | { kind: 'contact' }
  | { kind: 'bot' }
  | { kind: 'human'; userId: string; name: string };

export interface Message {
  id: string;
  conversationId: string;
  direction: 'in' | 'out';
  author: MessageAuthor;
  body: string;
  status: 'delivered' | 'read' | 'failed' | null;
  error: string | null;
  createdAt: number;
}

export interface SimulationState {
  nodeId: string | null;
  variables?: Record<string, unknown>;
}

/** Qué resultado simula el chat de prueba para las llamadas a APIs. */
export type ApiTestMode = 'sample' | 'empty' | 'error';

export interface SimulationResult {
  state: SimulationState;
  replies: string[];
  /** Opciones disponibles en el nodo actual. */
  options: string[];
  /** La conversación pasó a esperar a un asesor. */
  handoff: boolean;
  /** Llamadas a APIs de este paso, para mostrarlas en el chat de prueba. */
  trace: string[];
}

/** Todo lo que necesita ver un usuario. */
export interface Snapshot {
  user: User;
  organization: Organization;
  /** Sin el dueño, que es fijo. */
  roles: Role[];
  members: User[];
  examples: Flow[];
  /** Vacío sin `flows.view`. */
  flows: Flow[];
  /** Nombres de los flujos para conectar a un bot. Vacío sin `bots.view`. */
  flowOptions: { id: string; name: string }[];
  /** Vacío sin `bots.view` ni `conversations.view`. */
  bots: Bot[];
  /** Vacío sin `conversations.view`. */
  conversations: Conversation[];
  /** Cuántas conversaciones más hay que no vinieron, por ser viejas. */
  hiddenConversations?: number;
  messages: Message[];
  /** Vacío sin `flows.view`. */
  apiConnections: ApiConnection[];
  /** Vacío sin `flows.view`. */
  aiConnections: AiConnection[];
  aiTasks: AiTasks;
  /** Vacío sin `bots.view`. */
  templates: MessageTemplate[];
}

/** Token personal para entrar por MCP desde un harness. El valor solo se ve al crearlo. */
export interface ApiToken {
  id: string;
  name: string;
  /** El comienzo del valor, para reconocerlo. */
  prefix: string;
  createdAt: string;
  lastUsedAt: string | null;
  /** null: no vence. */
  expiresAt: string | null;
}

/** Una herramienta que pide el asistente. `invalid`: los argumentos no eran un objeto JSON. */
export interface AssistantToolCall {
  id: string;
  name: string;
  input: Record<string, unknown>;
  invalid?: boolean;
}

/**
 * Un turno de la charla del asistente como la lee el modelo. `raw` es lo que devolvió el
 * proveedor en un turno del asistente y vuelve tal cual (el pensamiento entre herramientas).
 */
export type AssistantMessage =
  | { role: 'user'; content: string }
  | { role: 'assistant'; content: string; toolCalls: AssistantToolCall[]; raw?: unknown }
  | { role: 'tool'; toolCallId: string; content: string; isError?: boolean };

/** Respuesta de `POST /api/ai-connections/:id/chat`. */
export interface AssistantTurn {
  text: string;
  toolCalls: AssistantToolCall[];
  raw?: unknown;
  cut?: boolean;
}
