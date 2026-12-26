// Opciones avanzadas de una conexión de IA: lo que se muestra según el modelo y las mismas
// reglas que el servicio ai (services/ai/app/models.go).
import type { AiEffort, AiModel, AiProviderId, AiThinking } from './types';

export const MIN_CONNECTION_TOKENS = 256;
export const MAX_CONNECTION_TOKENS = 16000;
/** Lo mínimo para pensar con presupuesto fijo (thinking `enabled`). */
export const ENABLED_MIN_TOKENS = 2048;

export const EFFORT_LABELS: Record<Exclude<AiEffort, ''>, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra high',
  max: 'Max',
};

export const ANTHROPIC_EFFORTS: Exclude<AiEffort, ''>[] = ['low', 'medium', 'high', 'xhigh', 'max'];
export const OPENAI_EFFORTS: Exclude<AiEffort, ''>[] = ['low', 'medium', 'high'];

/** Saca el prefijo que algunas pasarelas ponen al nombre (us.anthropic.claude-…, anthropic/claude-…). */
const family = (model: string) => {
  const at = model.indexOf('claude-');
  return at >= 0 ? model.slice(at).replace(/(\d)\.(\d)/g, '$1-$2') : model;
};

/** Fable, Mythos y Opus 5.5 no permiten apagar el pensamiento. */
export const alwaysThinks = (model: string) => {
  const name = family(model);
  return ['claude-fable-', 'claude-mythos-', 'claude-opus-5-5', 'claude-opus-5-6', 'claude-sonnet-5-6'].some((prefix) => name.startsWith(prefix));
};

/** Modelos de OpenAI que razonan y aceptan esfuerzo: o1, o3, o4 y gpt-5, sin las variantes de chat ni los primeros o1. */
export function reasons(model: string): boolean {
  model = model.slice(model.lastIndexOf('/') + 1);
  if (model.includes('-chat') || model.startsWith('o1-mini') || model.startsWith('o1-preview')) return false;
  return ['o1', 'o3', 'o4', 'gpt-5'].some((prefix) => model.startsWith(prefix));
}

/** Opciones de pensamiento para el modelo. Un valor guardado que la lista no trae se conserva. */
export function thinkingOptions(model: AiModel | null, value: AiThinking): { value: AiThinking; label: string }[] {
  const modes = [...(model?.thinking ?? [])];
  if (value && !modes.includes(value)) modes.push(value);
  return [
    { value: '', label: "Model's default" },
    ...modes.map((mode) => ({ value: mode, label: mode === 'off' ? "Don't think" : 'Think' })),
  ];
}

/** Niveles de esfuerzo para el modelo. Sin pensar, Claude acepta hasta High. */
export function effortOptions(model: AiModel | null, thinking: AiThinking, value: AiEffort): { value: AiEffort; label: string }[] {
  let levels = [...(model?.efforts ?? [])];
  if (thinking === 'off') levels = levels.filter((level) => level !== 'xhigh' && level !== 'max');
  if (value && !levels.includes(value)) levels.push(value);
  return [{ value: '', label: "Model's default" }, ...levels.map((level) => ({ value: level, label: EFFORT_LABELS[level] }))];
}

/** Al cambiar de modelo, deja solo las opciones que el nuevo admite. */
export function fitOptions(model: AiModel | null, thinking: AiThinking, effort: AiEffort): { thinking: AiThinking; effort: AiEffort } {
  if (!model) return { thinking, effort };
  const nextThinking: AiThinking = thinking && model.thinking.includes(thinking) ? thinking : '';
  let nextEffort: AiEffort = effort && model.efforts.includes(effort) ? effort : '';
  if (nextThinking === 'off' && (nextEffort === 'xhigh' || nextEffort === 'max')) nextEffort = '';
  return { thinking: nextThinking, effort: nextEffort };
}

/** Mismas reglas que cleanOptions en el servicio ai. Devuelve un mensaje para la interfaz, o "". */
export function checkOptions(provider: AiProviderId, model: string, maxTokens: number, thinking: AiThinking, effort: AiEffort): string {
  if (maxTokens !== 0 && (!Number.isInteger(maxTokens) || maxTokens < MIN_CONNECTION_TOKENS || maxTokens > MAX_CONNECTION_TOKENS)) {
    return 'The max tokens must be between 256 and 16,000, or empty to let Botear choose.';
  }
  if (thinking && provider !== 'anthropic') return "This provider doesn't let you set the thinking. Choose a model that thinks, or one that doesn't.";
  if (thinking === 'enabled' && maxTokens !== 0 && maxTokens < ENABLED_MIN_TOKENS) return 'To think, this model needs at least 2,048 tokens per answer.';
  if (thinking === 'off' && alwaysThinks(model)) return 'This model always thinks. Lower the effort to make it think less.';
  if (thinking === 'off' && (effort === 'xhigh' || effort === 'max')) return "A model that doesn't think can only use effort Low, Medium or High.";
  if (!effort) return '';
  if (provider === 'anthropic') return ANTHROPIC_EFFORTS.includes(effort) ? '' : 'Choose an effort level.';
  if (provider === 'openai') {
    if (!reasons(model)) return "This model doesn't reason, so it has no effort to set.";
    return OPENAI_EFFORTS.includes(effort) ? '' : 'Choose an effort level.';
  }
  return "This provider doesn't let you set the effort.";
}

/** Qué decir cuando el modelo no trae opciones de pensamiento ni de esfuerzo. */
export function noOptionsHint(provider: AiProviderId, model: string, listed: boolean, inList: boolean, failed = false): string {
  if (provider === 'deepseek') return "DeepSeek doesn't let you set the thinking: deepseek-reasoner thinks and deepseek-chat doesn't.";
  if (provider === 'lmstudio') return "Thinking depends on the model loaded in LM Studio. Botear leaves out what it writes between <think> tags.";
  if (provider === 'gemini' || provider === 'groq' || provider === 'openrouter' || provider === 'opencode') return "Botear doesn't set the thinking with this provider: each model thinks as it does by default.";
  if (failed) return "The models couldn't be loaded, so the thinking options for yours aren't known.";
  if (!listed) return 'Load the models to see the thinking options for yours.';
  if (!model.trim()) return 'Choose a model to see its thinking options.';
  if (!inList) return "This model isn't in the provider's list, so its thinking options aren't known.";
  return "This model doesn't have thinking options.";
}
