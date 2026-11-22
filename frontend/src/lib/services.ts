// Registro de servicios. Sumar otro (por ejemplo, Telegram) es agregar su entrada
// acá y su carpeta `sender/<servicio>` en el backend: las pantallas salen de estos datos.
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
  /** Cómo se llama lo que identifica al bot para sus contactos. */
  addressLabel: string;
  addressHelp: string;
  /** Cómo llama el servicio al token que Botear genera para el webhook. */
  webhookTokenLabel: string;
  /** Tiempo para responder con texto libre. `null` indica que no hay límite. */
  replyWindowMs: number | null;
  webhookPath: (botId: string) => string;
  setupHelp: string;
  webhookHelp: string;
  fields: ServiceField[];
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
    templates: {
      accountField: 'wabaId',
      accountLabel: 'WhatsApp Business Account',
      managerLabel: 'WhatsApp Manager',
    },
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
