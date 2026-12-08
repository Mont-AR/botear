// Registro de servicios. Sumar otro es agregar su entrada acá y su carpeta
// `sender/<servicio>` en el backend: las pantallas salen de estos datos.
import type { Bot, ServiceId } from './types';

export interface ServiceField {
  id: string;
  label: string;
  help: string;
  /** Un secreto se puede reemplazar, pero la API nunca lo devuelve. */
  secret?: boolean;
  required?: boolean;
  pattern?: { regex: RegExp; message: string };
}

export interface ServiceDefinition {
  id: ServiceId;
  label: string;
  shortLabel: string;
  provider: string;
  /** Una línea para el selector de servicios. */
  description: string;
  /** Lo que conviene saber antes de elegirlo. */
  traits: string[];
  /** Color de la marca, para el ícono del selector. */
  color: string;
  /** Cómo se llama lo que identifica al bot para sus contactos. */
  addressLabel: string;
  addressHelp: string;
  /** Cómo llama el servicio al token que Botear genera para el webhook. `null` si no usa uno. */
  webhookTokenLabel: string | null;
  /** Tiempo para responder con texto libre. `null` indica que no hay límite. */
  replyWindowMs: number | null;
  webhookPath: (botId: string) => string;
  setupHelp: string;
  webhookHelp: string;
  fields: ServiceField[];
  /** El campo que identifica la cuenta: si cambia, la dirección leída deja de valer. */
  identityField: string;
  /** Los templates son propios de cada servicio. `null` si no los tiene: el bot no muestra esa vista. */
  templates: { accountField: string; accountLabel: string; managerLabel: string } | null;
}

const digits = (label: string) => ({ regex: /^\d+$/, message: `${label} must contain only digits.` });

export const SERVICES: Record<ServiceId, ServiceDefinition> = {
  meta: {
    id: 'meta',
    label: 'WhatsApp (Meta)',
    shortLabel: 'WhatsApp',
    provider: 'Meta',
    description: 'Reply to customers on their WhatsApp number through the Meta Cloud API.',
    traits: ['24-hour reply window', 'Message templates'],
    color: '#25d366',
    addressLabel: 'Phone number',
    addressHelp: 'Read from Meta when you test the connection.',
    webhookTokenLabel: 'Verify token',
    replyWindowMs: 24 * 60 * 60 * 1000,
    webhookPath: (botId) => `/webhooks/meta/${botId}`,
    setupHelp: 'You can find these values in your app at Meta for Developers, under WhatsApp.',
    webhookHelp: 'In your Meta app, go to WhatsApp > Configuration, paste this URL and the verify token below, and subscribe to the messages field.',
    fields: [
      {
        id: 'phoneNumberId',
        label: 'Phone number ID',
        help: 'WhatsApp > API Setup.',
        required: true,
        pattern: digits('Phone number ID'),
      },
      {
        id: 'wabaId',
        label: 'WhatsApp Business Account ID',
        help: 'WhatsApp > API Setup.',
        required: true,
        pattern: digits('WhatsApp Business Account ID'),
      },
      {
        id: 'accessToken',
        label: 'Access token',
        help: 'A permanent system user token with the WhatsApp messaging and management permissions.',
        secret: true,
        required: true,
      },
      { id: 'appSecret', label: 'App secret', help: 'App settings > Basic. Used to verify incoming webhooks.', secret: true, required: true },
    ],
    identityField: 'phoneNumberId',
    templates: {
      accountField: 'wabaId',
      accountLabel: 'WhatsApp Business Account',
      managerLabel: 'WhatsApp Manager',
    },
  },
  telegram: {
    id: 'telegram',
    label: 'Telegram',
    shortLabel: 'Telegram',
    provider: 'Telegram',
    description: 'Run the flow in a Telegram bot. You only need the token from @BotFather.',
    traits: ['No reply window', 'Single token'],
    color: '#229ed9',
    addressLabel: 'Bot username',
    addressHelp: 'Read from Telegram when you test the connection.',
    webhookTokenLabel: 'Secret token',
    replyWindowMs: null,
    webhookPath: (botId) => `/webhooks/telegram/${botId}`,
    setupHelp: 'Open @BotFather in Telegram, send /newbot, and copy the token it gives you.',
    webhookHelp: 'Botear registers this URL with setWebhook when you test the connection. Telegram sends the secret token in every request so Botear can verify it.',
    fields: [
      {
        id: 'botToken',
        label: 'Bot token',
        help: 'Looks like 123456789:AA… Keep it private: anyone with it controls the bot.',
        secret: true,
        required: true,
      },
    ],
    identityField: 'botToken',
    templates: null,
  },
  slack: {
    id: 'slack',
    label: 'Slack',
    shortLabel: 'Slack',
    provider: 'Slack',
    description: 'Answer direct messages and mentions in a Slack workspace.',
    traits: ['No reply window', 'Internal teams'],
    color: '#4a154b',
    addressLabel: 'Workspace',
    addressHelp: 'Read from Slack when you test the connection.',
    webhookTokenLabel: null,
    replyWindowMs: null,
    webhookPath: (botId) => `/webhooks/slack/${botId}`,
    setupHelp: 'Create an app at api.slack.com/apps, add the chat:write, im:history and app_mentions:read scopes, and install it in your workspace.',
    webhookHelp: 'In your Slack app, go to Event Subscriptions, paste this URL as the Request URL, and subscribe to the message.im and app_mention bot events.',
    fields: [
      {
        id: 'appId',
        label: 'App ID',
        help: 'Basic Information > App Credentials.',
        required: true,
        pattern: { regex: /^A[A-Z0-9]+$/, message: 'App ID starts with A and has only uppercase letters and digits.' },
      },
      {
        id: 'botToken',
        label: 'Bot User OAuth Token',
        help: 'OAuth & Permissions. Starts with xoxb-.',
        secret: true,
        required: true,
      },
      { id: 'signingSecret', label: 'Signing secret', help: 'Basic Information > App Credentials. Used to verify incoming events.', secret: true, required: true },
    ],
    identityField: 'botToken',
    templates: null,
  },
};

export const SERVICE_IDS = Object.keys(SERVICES) as ServiceId[];

export const CONNECTION_LABELS: Record<Bot['connection']['status'], { label: string; tone: string }> = {
  not_configured: { label: 'Not connected', tone: 'warn' },
  untested: { label: 'Not tested', tone: 'warn' },
  connected: { label: 'Connected', tone: 'ok' },
};

/** La cuenta que guarda los templates de este bot. */
export const templateAccount = (bot: Bot): string | null => {
  const templates = SERVICES[bot.service].templates;
  return (templates && bot.connection.values[templates.accountField]) || null;
};

export const botAddress = (bot: Bot): string | null => bot.connection.address;
