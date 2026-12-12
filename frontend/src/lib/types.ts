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

/** Cada instalación tiene una sola organización. */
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

export type FlowNode = MessageNode | ApiNode | AiNode;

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
export type ServiceId = 'meta' | 'telegram';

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
}

export type AiProviderId = 'anthropic' | 'openai' | 'deepseek' | 'lmstudio';

export interface AiProvider {
  id: AiProviderId;
  name: string;
  /** URL que se usa si la conexión no trae otra. Vacía: hay que cargarla. */
  defaultUrl: string;
  keyRequired: boolean;
  modelPlaceholder: string;
}

/** Igual que en el servicio ai (`services/ai/app/providers.go`). */
export const AI_PROVIDERS: AiProvider[] = [
  { id: 'anthropic', name: 'Claude (Anthropic)', defaultUrl: 'https://api.anthropic.com', keyRequired: true, modelPlaceholder: 'claude-opus-5-5' },
  { id: 'openai', name: 'ChatGPT (OpenAI)', defaultUrl: 'https://api.openai.com/v1', keyRequired: true, modelPlaceholder: 'Model name from your OpenAI account' },
  { id: 'deepseek', name: 'DeepSeek', defaultUrl: 'https://api.deepseek.com', keyRequired: true, modelPlaceholder: 'deepseek-chat' },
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
}

export interface AiConnectionInput {
  name: string;
  provider: AiProviderId;
  model: string;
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
  messages: Message[];
  /** Vacío sin `flows.view`. */
  apiConnections: ApiConnection[];
  /** Vacío sin `flows.view`. */
  aiConnections: AiConnection[];
  /** Vacío sin `bots.view`. */
  templates: MessageTemplate[];
}
