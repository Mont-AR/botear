// Reglas de los templates de WhatsApp, según la documentación de Meta. Sirven para avisar
// antes de enviar a revisión; la decisión final siempre es de Meta.
import type { TemplateContent } from './types';

export const TEMPLATE_LIMITS = { name: 512, header: 60, body: 1024, footer: 60, buttons: 10, buttonText: 25 };

export const TEMPLATE_LANGUAGES = [
  { id: 'en_US', label: 'English (US)' },
  { id: 'es', label: 'Spanish' },
  { id: 'es_AR', label: 'Spanish (Argentina)' },
  { id: 'es_MX', label: 'Spanish (Mexico)' },
  { id: 'pt_BR', label: 'Portuguese (Brazil)' },
];

export const TEMPLATE_STATUS: Record<string, { label: string; tone: string }> = {
  pending: { label: 'In review', tone: 'warn' },
  approved: { label: 'Approved', tone: 'ok' },
  rejected: { label: 'Rejected', tone: 'danger' },
  paused: { label: 'Paused', tone: 'warn' },
};

const variablesIn = (text: string) => [...text.matchAll(/\{\{\s*(\d+)\s*\}\}/g)].map((match) => match[1]);

/** Números de variable que usa el template, en orden y sin repetir. */
export const templateVariables = (content: Pick<TemplateContent, 'header' | 'body'>): string[] =>
  [...new Set([...variablesIn(content.header), ...variablesIn(content.body)])].sort((a, b) => Number(a) - Number(b));

export function validateTemplateName(name: string): string | null {
  if (!name) return 'The template needs a name.';
  if (!/^[a-z0-9_]+$/.test(name)) return 'Names can only have lowercase letters, numbers, and underscores.';
  if (name.length > TEMPLATE_LIMITS.name) return `The name is over ${TEMPLATE_LIMITS.name} characters.`;
  return null;
}

export function validateTemplateContent(content: TemplateContent): string[] {
  const issues: string[] = [];
  const body = content.body.trim();
  if (!body) issues.push('The body is required.');
  if (body.length > TEMPLATE_LIMITS.body) issues.push(`The body is over ${TEMPLATE_LIMITS.body} characters.`);
  if (/^\{\{\s*\d+\s*\}\}/.test(body) || /\{\{\s*\d+\s*\}\}$/.test(body)) {
    issues.push("The body can't start or end with a variable.");
  }
  if (content.header.length > TEMPLATE_LIMITS.header) issues.push(`The header is over ${TEMPLATE_LIMITS.header} characters.`);
  if (variablesIn(content.header).length > 1) issues.push('The header can have one variable at most.');
  if (content.footer.length > TEMPLATE_LIMITS.footer) issues.push(`The footer is over ${TEMPLATE_LIMITS.footer} characters.`);
  if (variablesIn(content.footer).length > 0) issues.push("The footer can't have variables.");

  const used = templateVariables(content);
  if (used.some((number, index) => Number(number) !== index + 1)) {
    issues.push('Number variables in order, starting at {{1}}.');
  }
  for (const number of used) {
    if (!content.samples[number]?.trim()) issues.push(`Add a sample value for {{${number}}}.`);
  }

  if (content.buttons.length > TEMPLATE_LIMITS.buttons) issues.push(`Use ${TEMPLATE_LIMITS.buttons} buttons at most.`);
  content.buttons.forEach((button, index) => {
    if (!button.text.trim()) issues.push(`Button ${index + 1} has no text.`);
    if (button.text.length > TEMPLATE_LIMITS.buttonText) {
      issues.push(`Button ${index + 1} is over ${TEMPLATE_LIMITS.buttonText} characters.`);
    }
    if (button.type === 'url' && !/^https:\/\/\S+\.\S+/.test(button.url ?? '')) {
      issues.push(`Button ${index + 1} needs an https:// link.`);
    }
  });
  return issues;
}

/** Texto con los valores de ejemplo, para la vista previa. */
export const fillSamples = (text: string, samples: Record<string, string>): string =>
  text.replace(/\{\{\s*(\d+)\s*\}\}/g, (whole, number: string) => samples[number]?.trim() || whole);
