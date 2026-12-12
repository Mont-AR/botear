import { inferSchema } from '../apiSchema';
import { defaultRoles } from '../permissions';
import { OWNER_ROLE } from '../types';
import type {
  AiConnection,
  ApiConnection,
  Bot,
  Conversation,
  Flow,
  FlowDefinition,
  Message,
  MessageAuthor,
  MessageNode,
  MessageTemplate,
  Organization,
  Role,
  User,
} from '../types';
import { renderNode } from './engine';

export interface MockDb {
  users: User[];
  organization: Organization;
  roles: Role[];
  flows: Flow[];
  bots: Bot[];
  conversations: Conversation[];
  messages: Message[];
  apiConnections: ApiConnection[];
  aiConnections: AiConnection[];
  templates: MessageTemplate[];
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

const bakery: FlowDefinition = {
  start: 'start',
  nodes: {
    start: {
      message: "Hi! This is La Espiga Bakery 🥖 How can we help you?",
      position: { x: 0, y: 120 },
      options: [
        { label: 'Opening hours', next: 'hours' },
        { label: 'Place an order', next: 'order' },
        { label: 'Talk to someone', next: 'person' },
      ],
    },
    hours: {
      message: "We're open Monday to Saturday, 7 am to 8 pm, and Sundays, 8 am to 1 pm.",
      position: { x: 340, y: 0 },
      options: [],
    },
    order: {
      message: 'When do you need it?',
      position: { x: 340, y: 150 },
      options: [
        { label: 'Today', next: 'order-today' },
        { label: 'Another day', next: 'order-later' },
      ],
    },
    person: {
      message: "Leave your question and we'll answer in this chat as soon as we can.",
      position: { x: 340, y: 350 },
      options: [],
      handoff: true,
    },
    'order-today': {
      message: "We take same-day orders until 5 pm. Stop by and we'll have it ready in 30 minutes.",
      position: { x: 680, y: 80 },
      options: [],
    },
    'order-later': {
      message: "With 24 hours' notice we can prepare whatever you need. Tell us what you'd like to order.",
      position: { x: 680, y: 240 },
      options: [],
    },
  },
};

const cakes: FlowDefinition = {
  start: 'start',
  nodes: {
    start: {
      message: 'Is your question about cakes or catering?',
      position: { x: 0, y: 60 },
      options: [
        { label: 'Cakes', next: 'cakes' },
        { label: 'Catering', next: 'catering' },
      ],
    },
    cakes: {
      message: "We make custom cakes with 48 hours' notice.",
      position: { x: 340, y: 0 },
      options: [],
    },
    catering: {
      message: 'We cater events for 20 people or more. Tell us the date of your event.',
      position: { x: 340, y: 150 },
      options: [],
    },
  },
};

const salon: FlowDefinition = {
  start: 'start',
  nodes: {
    start: {
      message: 'Hello, welcome to the hair salon. What do you need?',
      position: { x: 0, y: 110 },
      options: [
        { label: 'Book an appointment', next: 'service' },
        { label: 'See prices', next: 'prices' },
      ],
    },
    service: {
      message: 'Which service would you like?',
      position: { x: 340, y: 0 },
      options: [
        { label: 'Haircut', next: 'time' },
        { label: 'Color', next: 'time' },
      ],
    },
    prices: {
      message: 'Haircut: $30. Color: from $80.',
      position: { x: 340, y: 240 },
      options: [{ label: 'Book an appointment', next: 'service' }],
    },
    time: {
      message: 'What time of day works best for you?',
      position: { x: 680, y: 0 },
      options: [
        { label: 'Morning', next: 'done' },
        { label: 'Afternoon', next: 'done' },
      ],
    },
    done: {
      message: "All set. We'll message you here to confirm the day and time.",
      position: { x: 1020, y: 40 },
      options: [],
    },
  },
};

const store: FlowDefinition = {
  start: 'start',
  nodes: {
    start: {
      message: 'Thanks for writing to us! What is your question about?',
      position: { x: 0, y: 120 },
      options: [
        { label: 'My shipment', next: 'shipping' },
        { label: 'Returns and exchanges', next: 'returns' },
        { label: 'Payment methods', next: 'payments' },
      ],
    },
    shipping: {
      message: 'You can track your shipment with the code we emailed you. Delivery takes 3 to 5 business days.',
      position: { x: 340, y: 0 },
      options: [],
    },
    returns: {
      message: 'You have 30 days to exchange your purchase, with the tag on and your receipt.',
      position: { x: 340, y: 140 },
      options: [],
    },
    payments: {
      message: 'We accept cards, bank transfers, and cash in store.',
      position: { x: 340, y: 280 },
      options: [],
    },
  },
};

// El ejemplo de una consulta a una API: buscar inmuebles con lo que eligió el contacto.
const propertySearch: FlowDefinition = {
  start: 'start',
  nodes: {
    start: {
      message: 'Hi! What are you looking for?',
      position: { x: 0, y: 120 },
      saveAs: 'operation',
      options: [
        { label: 'I want to rent', value: 'rent', next: 'zone' },
        { label: 'I want to buy', value: 'sale', next: 'zone' },
        { label: 'Talk to an agent', next: 'agent' },
      ],
    },
    zone: {
      message: 'Which neighborhood are you interested in?',
      position: { x: 340, y: 40 },
      options: [],
      saveAs: 'zone',
      freeText: { next: 'search' },
    },
    search: {
      kind: 'api',
      connectionId: 'api-catalog',
      method: 'GET',
      path: '/properties?operation={{operation}}&zone={{zone}}',
      body: '',
      saveAs: 'properties',
      listPath: 'items',
      itemTemplate: '{{title}} · {{price}}\n{{url}}',
      maxItems: 3,
      sampleResponse: JSON.stringify(
        {
          items: [
            { title: '2-room apartment, Palermo', price: 'USD 650/month', url: 'https://example.com/p/1041' },
            { title: '3-room apartment, Palermo', price: 'USD 890/month', url: 'https://example.com/p/1187' },
          ],
        },
        null,
        2,
      ),
      onSuccess: 'results',
      onEmpty: 'none',
      onError: 'failed',
      position: { x: 680, y: 40 },
    },
    results: {
      message: 'We found {{properties.count}} in {{zone}}:\n\n{{properties.list}}',
      position: { x: 1020, y: -120 },
      options: [
        { label: 'Search again', next: 'start' },
        { label: 'Talk to an agent', next: 'agent' },
      ],
    },
    none: {
      message: "We didn't find anything in {{zone}} right now.",
      position: { x: 1020, y: 90 },
      options: [
        { label: 'Search again', next: 'start' },
        { label: 'Talk to an agent', next: 'agent' },
      ],
    },
    failed: {
      message: "We can't check the catalog right now. An agent can help you.",
      position: { x: 1020, y: 300 },
      options: [{ label: 'Talk to an agent', next: 'agent' }],
    },
    agent: {
      message: 'An agent will write to you in this chat shortly.',
      position: { x: 1360, y: 150 },
      options: [],
      handoff: true,
    },
  },
};

/** Para probar la detección de endpoints sin tener un documento a mano. */
export const DEMO_OPENAPI = JSON.stringify(
  {
    openapi: '3.0.3',
    info: { title: 'Property catalog', version: '1.0.0' },
    paths: {
      '/properties': {
        get: {
          summary: 'Search properties',
          responses: {
            '200': {
              description: 'OK',
              content: {
                'application/json': {
                  schema: {
                    type: 'object',
                    properties: {
                      total: { type: 'integer' },
                      items: { type: 'array', items: { $ref: '#/components/schemas/Property' } },
                    },
                  },
                },
              },
            },
          },
        },
      },
      '/contacts': {
        post: {
          summary: 'Register an interested contact',
          responses: {
            '201': {
              description: 'Created',
              content: {
                'application/json': {
                  schema: { type: 'object', properties: { id: { type: 'string' }, created: { type: 'boolean' } } },
                },
              },
            },
          },
        },
      },
      '/properties/{id}': {
        delete: { summary: 'Remove a property', responses: { '204': { description: 'Removed' } } },
      },
    },
    components: {
      schemas: {
        Property: {
          type: 'object',
          properties: { id: { type: 'integer' }, title: { type: 'string' }, price: { type: 'string' }, available: { type: 'boolean' } },
        },
      },
    },
  },
  null,
  2,
);

export function createSeed(now = Date.now()): MockDb {
  const users: User[] = [
    { id: 'u-ana', name: 'Ana Ferreyra', email: 'ana@laespiga.demo', role: OWNER_ROLE },
    { id: 'u-bruno', name: 'Bruno Sosa', email: 'bruno@laespiga.demo', role: 'agent' },
    { id: 'u-carla', name: 'Carla Paz', email: 'carla@laespiga.demo', role: 'admin' },
    { id: 'u-eli', name: 'Eli Rojas', email: 'eli@laespiga.demo', role: null },
  ];

  const flows: Flow[] = [
    {
      id: 'f-bakery',
      isExample: false,
      name: 'Store front desk',
      description: 'Opening hours, orders, and handoff to a person.',
      definition: bakery,
      createdBy: 'u-ana',
      updatedAt: now - 2 * HOUR,
    },
    {
      id: 'f-cakes',
      isExample: false,
      name: 'Cakes and catering',
      description: 'Questions about special orders.',
      definition: cakes,
      createdBy: 'u-bruno',
      updatedAt: now - 30 * HOUR,
    },
    {
      id: 'ex-salon',
      isExample: true,
      name: 'Hair salon appointments',
      description: 'Multi-step booking with a path that is reused.',
      definition: salon,
      createdBy: null,
      updatedAt: now,
    },
    {
      id: 'ex-property',
      isExample: true,
      name: 'Property search with an API',
      description: 'Asks what the contact needs, checks an external catalog, and shows the results.',
      definition: propertySearch,
      createdBy: null,
      updatedAt: now,
    },
    {
      id: 'ex-store',
      isExample: true,
      name: 'Online store FAQ',
      description: 'Quick answers to the most common questions.',
      definition: store,
      createdBy: null,
      updatedAt: now,
    },
  ];

  const bots: Bot[] = [
    {
      id: 'b-espiga',
      name: 'Front desk',
      service: 'meta',
      flowId: 'f-bakery',
      status: 'active',
      connection: {
        values: {
          phoneNumberId: '100000000000001',
          wabaId: '200000000000001',
        },
        secretsSet: ['accessToken', 'appSecret'],
        status: 'connected',
        address: '+54 9 11 5550-0100',
        webhookToken: 'demo-token-front-desk',
      },
    },
    {
      id: 'b-sales',
      name: 'Sales',
      service: 'meta',
      flowId: 'f-bakery',
      status: 'active',
      connection: {
        values: {
          phoneNumberId: '100000000000002',
          wabaId: '200000000000001',
        },
        secretsSet: ['accessToken', 'appSecret'],
        status: 'connected',
        address: '+54 9 11 5550-0200',
        webhookToken: 'demo-token-sales',
      },
    },
    {
      id: 'b-support',
      name: 'Support',
      service: 'meta',
      flowId: 'f-bakery',
      status: 'active',
      connection: { values: {}, secretsSet: [], status: 'not_configured', address: null, webhookToken: 'demo-token-support' },
    },
  ];

  const conversations: Conversation[] = [
    {
      id: 'c-marta',
      botId: 'b-espiga',
      contactName: 'Marta Giménez',
      contact: '5491155501001',
      currentNode: 'order',
      variables: {},
      handledBy: 'bot',
      assignedTo: null,
      lastInboundAt: now - 6 * MINUTE,
    },
    {
      id: 'c-julian',
      botId: 'b-sales',
      contactName: 'Julián Vera',
      contact: '5491155501002',
      currentNode: 'person',
      variables: {},
      handledBy: 'agent',
      assignedTo: 'u-bruno',
      lastInboundAt: now - 19 * MINUTE,
    },
    {
      id: 'c-sofia',
      botId: 'b-sales',
      contactName: 'Sofía Acuña',
      contact: '5491155501003',
      currentNode: 'hours',
      variables: {},
      handledBy: 'bot',
      assignedTo: null,
      lastInboundAt: now - 3 * HOUR,
    },
    {
      id: 'c-ramiro',
      botId: 'b-espiga',
      contactName: 'Ramiro Ortiz',
      contact: '5491155501004',
      currentNode: 'person',
      variables: {},
      handledBy: 'agent',
      assignedTo: 'u-ana',
      lastInboundAt: now - 41 * HOUR,
    },
    {
      id: 'c-lucia',
      botId: 'b-espiga',
      contactName: 'Lucía Benítez',
      contact: '5491155501005',
      currentNode: 'person',
      variables: {},
      handledBy: 'waiting',
      assignedTo: null,
      lastInboundAt: now - 12 * MINUTE,
    },
  ];

  const bruno: MessageAuthor = { kind: 'human', userId: 'u-bruno', name: 'Bruno Sosa' };
  let sequence = 0;
  const contact = (conversationId: string, body: string, ago: number): Message => ({
    id: `m-seed-${sequence++}`,
    conversationId,
    direction: 'in',
    author: { kind: 'contact' },
    body,
    status: null,
    error: null,
    createdAt: now - ago,
  });
  const reply = (
    conversationId: string,
    body: string,
    ago: number,
    author: MessageAuthor = { kind: 'bot' },
  ): Message => ({
    id: `m-seed-${sequence++}`,
    conversationId,
    direction: 'out',
    author,
    body,
    status: 'read',
    error: null,
    createdAt: now - ago,
  });
  const node = (id: string) => renderNode(bakery.nodes[id] as MessageNode);

  const messages: Message[] = [
    contact('c-marta', 'Hi!', 8 * MINUTE),
    reply('c-marta', node('start'), 8 * MINUTE - 2000),
    contact('c-marta', '2', 6 * MINUTE),
    reply('c-marta', node('order'), 6 * MINUTE - 2000),

    contact('c-julian', 'Hello, do you make gluten-free bread?', 22 * MINUTE),
    reply('c-julian', node('start'), 22 * MINUTE - 2000),
    contact('c-julian', '3', 19 * MINUTE),
    reply('c-julian', node('person'), 19 * MINUTE - 2000),
    reply('c-julian', 'Hi Julián! Yes, on Tuesdays and Fridays. Would you like us to save you some?', 17 * MINUTE, bruno),

    contact('c-sofia', 'hi, what time do you open?', 3 * HOUR + 2 * MINUTE),
    reply('c-sofia', node('start'), 3 * HOUR + 2 * MINUTE - 2000),
    contact('c-sofia', 'opening hours', 3 * HOUR),
    reply('c-sofia', node('hours'), 3 * HOUR - 2000),

    contact('c-ramiro', 'I want to order 3 dozen croissants for Friday', 41 * HOUR),
    reply('c-ramiro', node('person'), 41 * HOUR - 2000),

    contact('c-lucia', 'Hi, can I change an order I already placed?', 14 * MINUTE),
    reply('c-lucia', node('start'), 14 * MINUTE - 2000),
    contact('c-lucia', '3', 12 * MINUTE),
    reply('c-lucia', node('person'), 12 * MINUTE - 2000),
  ];

  return {
    users,
    organization: { name: 'La Espiga Bakery', timeZone: 'America/Argentina/Buenos_Aires' },
    // El caso de ejemplo: el rol Agent responde solo en Sales. En los demás bots puede leer.
    roles: defaultRoles().map((role) =>
      role.id === 'agent'
        ? { ...role, conversationDefault: ['conversations.view'], conversationOverrides: { 'b-sales': role.conversationDefault } }
        : role,
    ),
    flows,
    bots,
    conversations,
    messages,
    aiConnections: [],
    apiConnections: [
      {
        id: 'api-catalog',
        name: 'Property catalog',
        baseUrl: 'https://api.example.com/v1',
        authHeader: 'Authorization',
        secretSet: true,
        endpoints: [
          {
            id: 'ep-search',
            method: 'GET',
            path: '/properties',
            description: 'Search properties by operation and neighborhood',
            source: 'detected',
            response: inferSchema({ items: [{ title: 'text', price: 'text', url: 'text' }] }),
          },
          {
            id: 'ep-property',
            method: 'GET',
            path: '/properties/{id}',
            description: 'One property with its details',
            source: 'detected',
            response: inferSchema({ id: 1, title: 'text', price: 'text', rooms: 2, available: true, photos: ['text'] }),
          },
          {
            id: 'ep-zones',
            method: 'GET',
            path: '/zones',
            description: 'Neighborhoods with properties',
            source: 'manual',
            response: inferSchema(['text']),
          },
        ],
      },
    ],
    templates: [
      {
        id: 't-order-ready',
        accountId: '200000000000001',
        name: 'order_ready',
        language: 'en_US',
        category: 'utility',
        status: 'approved',
        rejectedReason: null,
        header: 'Your order is ready',
        body: 'Hi {{1}}, your order {{2}} is ready for pickup. See you soon!',
        footer: 'La Espiga Bakery',
        samples: { '1': 'Marta', '2': '#1042' },
        buttons: [{ type: 'quick_reply', text: 'On my way' }],
        updatedAt: now - 30 * HOUR,
      },
      {
        id: 't-weekend',
        accountId: '200000000000001',
        name: 'weekend_special',
        language: 'en_US',
        category: 'marketing',
        status: 'pending',
        rejectedReason: null,
        header: '',
        body: 'This weekend, {{1}} comes with a free coffee. Order yours today.',
        footer: '',
        samples: { '1': 'any dozen of croissants' },
        buttons: [{ type: 'url', text: 'See the menu', url: 'https://example.com/menu' }],
        updatedAt: now - 2 * HOUR,
      },
      {
        id: 't-reminder',
        accountId: '200000000000001',
        name: 'pickup_reminder',
        language: 'es_AR',
        category: 'utility',
        status: 'rejected',
        rejectedReason: 'Meta found content that does not follow its template guidelines.',
        header: '',
        body: 'Hola {{1}}, tu pedido te espera hasta las {{2}}.',
        footer: '',
        samples: { '1': 'Julián', '2': '20 h' },
        buttons: [],
        updatedAt: now - 50 * HOUR,
      },
    ],
  };
}
