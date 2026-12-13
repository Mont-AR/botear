// La charla con el asistente de la barra lateral. Vive fuera de la barra: si la persona la
// esconde, el asistente sigue trabajando y ella sigue usando Botear a mano.
import { api, ApiError } from '../api';
import { router } from '../router.svelte';
import { store } from '../store.svelte';
import type { AssistantMessage, AssistantToolCall } from '../types';
import { ASSISTANT_SYSTEM } from './prompt';
import { runTool, TOOLS, type AssistantCard, type ToolContext } from './tools';

/** Lo que se ve en la barra. La conversación que lee el modelo va aparte, en `wire`. */
export type AssistantEntry =
  | { id: number; kind: 'user' | 'assistant' | 'notice'; text: string }
  | { id: number; kind: 'step'; text: string; failed: boolean }
  | { id: number; kind: 'card'; card: AssistantCard; done: boolean }
  | { id: number; kind: 'error'; text: string };

type NewEntry = AssistantEntry extends infer E ? (E extends unknown ? Omit<E, 'id'> : never) : never;

/** Vueltas con herramientas por cada mensaje, para que el asistente no siga sin fin. */
export const MAX_ROUNDS = 25;
/** El servicio acepta hasta 1 MB y 400 mensajes por turno: se corta antes. */
export const MAX_WIRE_CHARS = 850_000;
export const MAX_WIRE_MESSAGES = 380;

const STORAGE_KEY = 'botear.assistant';
const INTRO_KEY = 'botear.assistant.introduced';

interface Saved {
  connectionId: string;
  entries: AssistantEntry[];
  wire: AssistantMessage[];
  open: boolean;
}

/** La pantalla que mira la persona, para que "este flujo" signifique algo. */
export function screenContext(segments: string[], data = store.data): string {
  const [section, id, page] = segments;
  if (section === 'flows' && id) {
    const flow = [...data.flows, ...data.examples].find((item) => item.id === id);
    return flow ? `The flow editor for “${flow.name}” (flow id ${flow.id}${flow.isExample ? ', a read-only example' : ''}).` : 'A flow that no longer exists.';
  }
  if (section === 'bots' && id) {
    const bot = data.bots.find((item) => item.id === id);
    return bot ? `The ${page ?? 'overview'} page of the bot “${bot.name}” (bot id ${bot.id}).` : 'A bot that no longer exists.';
  }
  if (section === 'bots') return 'The list of bots.';
  if (section === 'settings' && id === 'apis') return 'The API connections settings.';
  if (section === 'settings' && id === 'ai') return 'The AI connections settings.';
  if (section === 'settings') return 'The settings.';
  return 'The list of flows.';
}

class AssistantSession {
  open = $state(false);
  running = $state(false);
  connectionId = $state('');
  entries = $state<AssistantEntry[]>([]);
  /** El OK que espera el asistente, si hay uno. */
  approval = $state<{ summary: string } | null>(null);
  /** La conversación tal como la lee el modelo. Solo se agrega al final. */
  private wire: AssistantMessage[] = [];
  private nextId = 1;
  private stopRequested = false;
  private resolveApproval: ((allowed: boolean) => void) | null = null;
  private restored = false;

  /** Hay asistente solo con una conexión de IA. */
  get available(): boolean {
    return store.ready && store.data.aiConnections.length > 0;
  }

  get tooLong(): boolean {
    return this.wire.length >= MAX_WIRE_MESSAGES || JSON.stringify(this.wire).length >= MAX_WIRE_CHARS;
  }

  get started(): boolean {
    return this.entries.length > 0;
  }

  /** Recupera la charla de esta pestaña y elige la conexión. Lo llama la barra al aparecer. */
  sync(): void {
    if (!this.restored) {
      this.restored = true;
      try {
        const saved = JSON.parse(sessionStorage.getItem(STORAGE_KEY) ?? 'null') as Saved | null;
        if (saved && Array.isArray(saved.entries) && Array.isArray(saved.wire)) {
          this.connectionId = saved.connectionId;
          this.entries = saved.entries;
          this.wire = saved.wire;
          this.open = saved.open;
          this.nextId = Math.max(0, ...saved.entries.map((entry) => entry.id)) + 1;
        }
      } catch {
        // Una charla guardada que no se puede leer se descarta.
      }
    }
    const connections = store.data.aiConnections;
    if (!connections.some((item) => item.id === this.connectionId)) {
      // La conexión de esta charla ya no existe: empieza otra con la primera.
      if (this.started && !this.running) this.reset();
      this.connectionId = connections[0]?.id ?? '';
    }
    // La primera vez que hay una conexión de IA, la barra se abre sola y propone por dónde empezar.
    if (connections.length > 0 && !localStorage.getItem(INTRO_KEY)) {
      localStorage.setItem(INTRO_KEY, '1');
      this.open = true;
    }
  }

  toggle(): void {
    this.open = !this.open;
    this.save();
  }

  /** Otra conexión es otra charla: cada proveedor lee su propia conversación. */
  useConnection(connectionId: string): void {
    if (connectionId === this.connectionId || this.running) return;
    this.connectionId = connectionId;
    this.reset();
  }

  reset(): void {
    if (this.running) return;
    this.entries = [];
    this.wire = [];
    this.save();
  }

  stop(): void {
    if (!this.running) return;
    this.stopRequested = true;
    this.answer(false);
  }

  answer(allowed: boolean): void {
    const resolve = this.resolveApproval;
    this.resolveApproval = null;
    this.approval = null;
    resolve?.(allowed);
  }

  async send(text: string): Promise<void> {
    text = text.trim();
    if (!text || this.running || !this.connectionId || this.tooLong) return;
    this.push({ kind: 'user', text });
    this.wire.push({ role: 'user', content: `<context>The person is looking at: ${screenContext(router.segments)}</context>\n\n${text}` });
    await this.loop();
  }

  /** Vuelve a pedir el turno que falló. La conversación no cambió. */
  async retry(): Promise<void> {
    if (this.running || this.wire.length === 0 || this.wire[this.wire.length - 1].role === 'assistant') return;
    this.entries = this.entries.filter((entry) => entry.kind !== 'error');
    await this.loop();
  }

  /** Guarda la clave de una API directo en Botear: nunca pasa por el modelo. */
  async saveKey(entryId: number, secret: string): Promise<boolean> {
    const entry = this.entries.find((item) => item.id === entryId);
    if (!entry || entry.kind !== 'card' || entry.card.kind !== 'key' || !secret.trim()) return false;
    const card = entry.card;
    const connection = store.data.apiConnections.find((item) => item.id === card.connectionId);
    if (!connection) {
      store.notify('This API connection no longer exists.', 'error');
      return false;
    }
    const saved = await store.run(
      () => api.saveApiConnection(connection.id, { name: connection.name, baseUrl: connection.baseUrl, authHeader: connection.authHeader || card.header, secret: secret.trim() }),
      'Key saved.',
    );
    if (saved === undefined) return false;
    entry.done = true;
    this.save();
    if (!this.running) void this.send(`I entered the key for “${connection.name}”.`);
    return true;
  }

  private push(entry: NewEntry): void {
    this.entries.push({ ...entry, id: this.nextId++ } as AssistantEntry);
  }

  private save(): void {
    try {
      const saved: Saved = { connectionId: this.connectionId, entries: $state.snapshot(this.entries) as AssistantEntry[], wire: this.wire, open: this.open };
      sessionStorage.setItem(STORAGE_KEY, JSON.stringify(saved));
    } catch {
      // Sin lugar en la pestaña: la charla sigue, solo no se recupera al recargar.
    }
  }

  private context(): ToolContext {
    return {
      data: () => store.data,
      refresh: () => store.refresh(),
      approve: (summary) =>
        new Promise<boolean>((resolve) => {
          if (this.stopRequested) return resolve(false);
          this.resolveApproval = resolve;
          this.approval = { summary };
        }),
    };
  }

  private async loop(): Promise<void> {
    this.running = true;
    this.stopRequested = false;
    const connectionId = this.connectionId;
    try {
      for (let round = 0; ; round++) {
        if (round >= MAX_ROUNDS) {
          this.push({ kind: 'notice', text: 'I paused after many steps. Tell me to continue if you want me to keep going.' });
          break;
        }
        if (this.tooLong) {
          this.push({ kind: 'notice', text: 'This chat got too long. Start a new chat to keep going.' });
          break;
        }
        let turn;
        try {
          turn = await api.assistantTurn(connectionId, { system: ASSISTANT_SYSTEM, messages: this.wire, tools: TOOLS });
        } catch (error) {
          if (error instanceof ApiError && error.code === 'unauthorized') {
            store.ready = false;
            store.screen = 'login';
          }
          this.push({ kind: 'error', text: error instanceof ApiError ? error.message : 'The assistant could not answer. Try again.' });
          break;
        }
        const calls: AssistantToolCall[] = turn.toolCalls ?? [];
        this.wire.push({ role: 'assistant', content: turn.text, toolCalls: calls, raw: turn.raw });
        if (turn.text) this.push({ kind: 'assistant', text: turn.cut ? `${turn.text}…` : turn.text });
        if (calls.length === 0) break;
        for (const call of calls) {
          if (this.stopRequested) {
            this.wire.push({ role: 'tool', toolCallId: call.id, content: 'The person stopped you before this step ran. Nothing was done.', isError: true });
            continue;
          }
          if (call.invalid) {
            this.wire.push({ role: 'tool', toolCallId: call.id, content: 'The arguments were not a valid JSON object. Send them again.', isError: true });
            continue;
          }
          const outcome = await runTool(call.name, call.input ?? {}, this.context());
          this.wire.push({ role: 'tool', toolCallId: call.id, content: outcome.content, isError: outcome.isError });
          this.push({ kind: 'step', text: outcome.note, failed: !!outcome.isError });
          if (outcome.card) this.push({ kind: 'card', card: outcome.card, done: false });
        }
        this.save();
        if (this.stopRequested) {
          this.push({ kind: 'notice', text: 'Stopped.' });
          break;
        }
      }
    } finally {
      this.running = false;
      this.stopRequested = false;
      this.answer(false);
      this.save();
    }
  }
}

export const assistant = new AssistantSession();
