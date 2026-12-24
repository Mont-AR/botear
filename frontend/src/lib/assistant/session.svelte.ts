// La charla con el asistente de la barra lateral. Vive fuera de la barra: si la persona la
// esconde, el asistente sigue trabajando y ella sigue usando Botear a mano.
import { aiLabel, connectionFor } from '../aiTasks';
import { api, ApiError } from '../api';
import { router } from '../router.svelte';
import { store } from '../store.svelte';
import type { AiConnection, AssistantMessage, AssistantToolCall } from '../types';
import { DELEGATE_NOTE, planFor, toolsFor, type Plan } from './delegate';
import { ASSISTANT_SYSTEM } from './prompt';
import { runTool, TOOLS, type AssistantCard, type ToolContext, type ToolOutcome, type ToolSpec } from './tools';
import { wholeRounds } from './wire';

/** Lo que se ve en la barra. La conversación que lee el modelo va aparte, en `wire`. */
export type AssistantEntry =
  | { id: number; kind: 'user' | 'assistant' | 'notice'; text: string }
  | { id: number; kind: 'step'; text: string; failed: boolean }
  | { id: number; kind: 'card'; card: AssistantCard; done: boolean }
  | { id: number; kind: 'error'; text: string };

type NewEntry = AssistantEntry extends infer E ? (E extends unknown ? Omit<E, 'id'> : never) : never;

/** Vueltas con herramientas por cada mensaje, para que el asistente no siga sin fin. */
export const MAX_ROUNDS = 25;
/** El servicio acepta pedidos de hasta 1 MB; queda lugar para la instrucción, las herramientas y un resultado más. */
export const MAX_REQUEST_BYTES = 1 << 20;
const MARGIN_BYTES = 120_000;
const bytes = (value: unknown) => new TextEncoder().encode(JSON.stringify(value)).length;
const FIXED_BYTES = bytes({ system: ASSISTANT_SYSTEM + DELEGATE_NOTE, tools: TOOLS });

export const MAX_WIRE_MESSAGES = 380;

/** Charlas anteriores que se guardan en la pestaña. */
export const MAX_CHATS = 20;

const STORAGE_KEY = 'botear.assistant';
const CHATS_KEY = 'botear.assistant.chats';
const INTRO_KEY = 'botear.assistant.introduced';

/** Una charla anterior, a la que se puede volver. */
export interface AssistantChat {
  id: string;
  title: string;
  /** Cuándo se dejó, en milisegundos. */
  at: number;
  connectionId: string;
  entries: AssistantEntry[];
  wire: AssistantMessage[];
}

interface Saved {
  connectionId: string;
  picked?: boolean;
  entries: AssistantEntry[];
  wire: AssistantMessage[];
  open: boolean;
}

/** Lo que piensa un modelo va firmado y no sirve para otro: sin eso, la charla la puede seguir cualquiera. */
const forAnotherModel = (wire: AssistantMessage[]): AssistantMessage[] =>
  wire.map((message) => (message.role === 'assistant' ? { role: message.role, content: message.content, toolCalls: message.toolCalls } : message));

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
  if (section === 'organization' && id === 'apis') return 'The API connections settings.';
  if (section === 'organization' && id === 'ai') return 'The AI connections settings.';
  if (section === 'organization') return 'The organization settings.';
  return 'The list of flows.';
}

class AssistantSession {
  open = $state(false);
  running = $state(false);
  connectionId = $state('');
  entries = $state<AssistantEntry[]>([]);
  /** Las charlas anteriores, de la más nueva a la más vieja. */
  chats = $state.raw<AssistantChat[]>([]);
  /** La persona eligió la conexión en la barra: no la cambia la que hace de asistente. */
  private picked = false;
  /** El OK que espera el asistente, si hay uno. */
  approval = $state<{ summary: string } | null>(null);
  /** La conversación tal como la lee el modelo. Solo se agrega al final, con `add`. */
  private wire: AssistantMessage[] = [];
  /** Tamaño y largo de `wire`, reactivos para que la barra sepa cuándo la charla es muy larga. */
  private wireBytes = $state(0);
  private wireCount = $state(0);
  /** Cambia cuando la charla se descarta (al salir), para que un ciclo viejo no siga escribiendo. */
  private generation = 0;
  private resetPending = false;
  private nextId = 1;
  private stopRequested = false;
  private resolveApproval: ((allowed: boolean) => void) | null = null;
  private restored = false;

  /** Hay asistente solo para el dueño de la organización y con una conexión de IA. */
  get available(): boolean {
    return store.ready && store.isOwner && store.data.aiConnections.length > 0;
  }

  get tooLong(): boolean {
    return this.wireCount >= MAX_WIRE_MESSAGES || FIXED_BYTES + this.wireBytes >= MAX_REQUEST_BYTES - MARGIN_BYTES;
  }

  get started(): boolean {
    return this.entries.length > 0;
  }

  /** Recupera la charla de esta pestaña y elige la conexión. Lo llama la barra al aparecer. */
  sync(): void {
    // Solo el dueño usa el asistente: con otra persona (en la demo, al cambiar de usuario) la charla se descarta.
    if (store.ready && !store.isOwner) {
      if (this.started || this.running) this.discard();
      return;
    }
    if (!this.restored) {
      this.restored = true;
      try {
        const saved = JSON.parse(sessionStorage.getItem(STORAGE_KEY) ?? 'null') as Saved | null;
        const chats = JSON.parse(sessionStorage.getItem(CHATS_KEY) ?? 'null') as AssistantChat[] | null;
        if (Array.isArray(chats)) this.chats = chats;
        if (saved && Array.isArray(saved.entries) && Array.isArray(saved.wire)) {
          this.connectionId = saved.connectionId;
          this.picked = !!saved.picked;
          this.entries = saved.entries;
          this.setWire(wholeRounds(saved.wire));
          this.open = saved.open;
          this.nextId = Math.max(0, ...saved.entries.map((entry) => entry.id)) + 1;
        }
      } catch {
        // Una charla guardada que no se puede leer se descarta.
      }
    }
    const connections = store.data.aiConnections;
    if (!connections.some((item) => item.id === this.connectionId)) {
      // La conexión de esta charla ya no existe: empieza otra con la del asistente, cuando termine el paso en curso.
      if (this.running) {
        this.resetPending = true;
        return;
      }
      this.picked = false;
      if (this.started) this.reset();
      this.connectionId = this.defaultConnection();
    } else if (!this.started && !this.picked) {
      this.connectionId = this.defaultConnection();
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
    this.picked = true;
    this.archive();
    this.connectionId = connectionId;
    this.save();
  }

  /** Empieza otra charla. La que estaba queda entre las anteriores. */
  reset(): void {
    if (this.running) return;
    this.archive();
    if (!this.picked) this.connectionId = this.defaultConnection();
    this.save();
  }

  /** Vuelve a una charla anterior. La que estaba abierta queda guardada. */
  resume(chatId: string): void {
    const chat = this.chats.find((item) => item.id === chatId);
    if (this.running || !chat) return;
    this.archive(chatId);
    const known = store.data.aiConnections.some((item) => item.id === chat.connectionId);
    this.connectionId = known ? chat.connectionId : this.defaultConnection();
    this.entries = chat.entries;
    this.setWire(known ? chat.wire : forAnotherModel(chat.wire));
    this.nextId = Math.max(0, ...chat.entries.map((entry) => entry.id)) + 1;
    this.save();
  }

  private defaultConnection(): string {
    return connectionFor(store.data, 'assistant')?.id ?? '';
  }

  /** Guarda la charla abierta entre las anteriores y la deja vacía. Saca de la lista a `leaving`, si va a abrirse. */
  private archive(leaving?: string): void {
    const chats = this.chats.filter((item) => item.id !== leaving);
    if (this.started) {
      const first = this.entries.find((entry) => entry.kind === 'user');
      chats.unshift({
        id: crypto.randomUUID(),
        title: first?.kind === 'user' ? first.text.replace(/\s+/g, ' ').slice(0, 80) : 'Chat',
        at: Date.now(),
        connectionId: this.connectionId,
        entries: $state.snapshot(this.entries) as AssistantEntry[],
        wire: wholeRounds(this.wire),
      });
    }
    this.chats = chats.slice(0, MAX_CHATS);
    this.entries = [];
    this.setWire([]);
    this.saveChats();
  }

  /** Si no entran en la pestaña, se dejan de guardar las más viejas. */
  private saveChats(): void {
    for (let count = this.chats.length; count >= 0; count--) {
      try {
        sessionStorage.setItem(CHATS_KEY, JSON.stringify(this.chats.slice(0, count)));
        return;
      } catch {
        // Se prueba con una menos.
      }
    }
  }

  /** Al salir de la cuenta: corta lo que esté corriendo y borra las charlas de la pestaña. */
  discard(): void {
    this.generation++;
    this.stopRequested = true;
    this.answer(false);
    this.running = false;
    this.entries = [];
    this.setWire([]);
    this.chats = [];
    this.picked = false;
    this.connectionId = '';
    this.open = false;
    try {
      sessionStorage.removeItem(STORAGE_KEY);
      sessionStorage.removeItem(CHATS_KEY);
    } catch {
      // Nada guardado que borrar.
    }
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

  /** Puede recibir un mensaje: hay conexión, no está trabajando y la charla no es muy larga. */
  get canSend(): boolean {
    return !this.running && !!this.connectionId && !this.tooLong;
  }

  /** Manda un mensaje de la persona. `false` si no se pudo mandar. */
  send(text: string): boolean {
    text = text.trim();
    if (!text || !this.canSend) return false;
    this.push({ kind: 'user', text });
    this.add({ role: 'user', content: `<context>The person is looking at: ${screenContext(router.segments)}</context>\n\n${text}` });
    void this.loop();
    return true;
  }

  /** Vuelve a pedir el turno que falló. La conversación no cambió. */
  async retry(): Promise<void> {
    if (this.running || this.wire.length === 0 || this.wire[this.wire.length - 1].role === 'assistant') return;
    if (this.entries[this.entries.length - 1]?.kind !== 'error') return;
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
    if (!this.running) this.send(`I entered the key for “${connection.name}”.`);
    return true;
  }

  private setWire(wire: AssistantMessage[]): void {
    this.wire = wire;
    this.wireCount = wire.length;
    this.wireBytes = bytes(wire);
  }

  private add(message: AssistantMessage): void {
    this.wire.push(message);
    this.wireCount = this.wire.length;
    this.wireBytes += bytes(message) + 1;
  }

  private push(entry: NewEntry): void {
    this.entries.push({ ...entry, id: this.nextId++ } as AssistantEntry);
  }

  private save(): void {
    try {
      const saved: Saved = { connectionId: this.connectionId, picked: this.picked, entries: $state.snapshot(this.entries) as AssistantEntry[], wire: wholeRounds(this.wire), open: this.open };
      sessionStorage.setItem(STORAGE_KEY, JSON.stringify(saved));
    } catch {
      // Sin lugar en la pestaña: la charla sigue, solo no se recupera al recargar.
    }
  }

  private context(author?: string): ToolContext {
    return {
      author,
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

  /** Hace un paso que pidió la IA de la charla, o se lo pasa a la IA de esa tarea. */
  private perform(call: AssistantToolCall, plan: Plan, connectionId: string, gone: () => boolean): Promise<ToolOutcome> {
    const delegate = plan.delegates[call.name];
    if (delegate) return this.delegate(delegate.connection, toolsFor(delegate.task), call.input?.instructions, gone);
    return this.use(call, plan.tools, store.data.aiConnections.find((item) => item.id === connectionId));
  }

  private async use(call: AssistantToolCall, tools: ToolSpec[], connection?: AiConnection): Promise<ToolOutcome> {
    if (!tools.some((tool) => tool.name === call.name)) {
      return { content: `You don't have a tool named "${call.name}".`, isError: true, note: 'Could not finish a step' };
    }
    return runTool(call.name, call.input ?? {}, this.context(connection && aiLabel(connection)));
  }

  /** Otra IA hace una parte del trabajo con sus herramientas. Su charla no se guarda: vuelve lo que contó al final. */
  private async delegate(connection: AiConnection, tools: ToolSpec[], instructions: unknown, gone: () => boolean): Promise<ToolOutcome> {
    const failed = (content: string): ToolOutcome => ({ content, isError: true, note: `“${connection.name}” could not finish` });
    if (typeof instructions !== 'string' || !instructions.trim()) return failed('"instructions" is missing.');
    const system = ASSISTANT_SYSTEM + DELEGATE_NOTE;
    const messages: AssistantMessage[] = [{ role: 'user', content: instructions.trim() }];
    this.push({ kind: 'notice', text: `Working on this with “${connection.name}”.` });
    for (let round = 0; round < MAX_ROUNDS; round++) {
      if (this.stopRequested) return failed('The person stopped this work. Some steps may be done: check with get_overview.');
      if (messages.length >= MAX_WIRE_MESSAGES || bytes({ system, tools, messages }) >= MAX_REQUEST_BYTES - MARGIN_BYTES) break;
      let turn;
      try {
        turn = await api.assistantTurn(connection.id, { system, messages, tools });
      } catch (error) {
        if (!gone() && error instanceof ApiError && error.code === 'unauthorized') store.leave();
        return failed(`The other AI failed: ${error instanceof ApiError ? error.message : 'it could not answer.'} Some steps may be done: check with get_overview.`);
      }
      if (gone()) return failed('');
      const calls: AssistantToolCall[] = turn.toolCalls ?? [];
      messages.push({ role: 'assistant', content: turn.text, toolCalls: calls, raw: turn.raw });
      if (calls.length === 0) return { content: turn.text || 'Done.', note: `“${connection.name}” finished its part` };
      for (const call of calls) {
        if (this.stopRequested || call.invalid) {
          const content = call.invalid ? 'The arguments were not a valid JSON object. Send them again.' : 'The person stopped you before this step ran.';
          messages.push({ role: 'tool', toolCallId: call.id, content, isError: true });
          continue;
        }
        const outcome = await this.use(call, tools, connection);
        if (gone()) return failed('');
        messages.push({ role: 'tool', toolCallId: call.id, content: outcome.content, isError: outcome.isError });
        this.push({ kind: 'step', text: outcome.note, failed: !!outcome.isError });
        if (outcome.card) this.push({ kind: 'card', card: outcome.card, done: false });
      }
    }
    return failed('The other AI took too many steps and paused. Check what is done with get_overview.');
  }

  private async loop(): Promise<void> {
    this.running = true;
    this.stopRequested = false;
    const connectionId = this.connectionId;
    const generation = this.generation;
    const gone = () => generation !== this.generation;
    const plan = planFor(store.data, connectionId);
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
          turn = await api.assistantTurn(connectionId, { system: ASSISTANT_SYSTEM, messages: this.wire, tools: plan.tools });
        } catch (error) {
          if (gone()) return;
          if (error instanceof ApiError && error.code === 'unauthorized') {
            store.leave();
            return;
          }
          this.push({ kind: 'error', text: error instanceof ApiError ? error.message : 'The assistant could not answer. Try again.' });
          break;
        }
        if (gone()) return;
        const calls: AssistantToolCall[] = turn.toolCalls ?? [];
        this.add({ role: 'assistant', content: turn.text, toolCalls: calls, raw: turn.raw });
        if (turn.text) this.push({ kind: 'assistant', text: turn.cut ? `${turn.text}…` : turn.text });
        if (calls.length === 0) break;
        for (const call of calls) {
          if (this.stopRequested) {
            this.add({ role: 'tool', toolCallId: call.id, content: 'The person stopped you before this step ran. Nothing was done.', isError: true });
            continue;
          }
          if (call.invalid) {
            this.add({ role: 'tool', toolCallId: call.id, content: 'The arguments were not a valid JSON object. Send them again.', isError: true });
            continue;
          }
          const outcome = await this.perform(call, plan, connectionId, gone);
          if (gone()) return;
          this.add({ role: 'tool', toolCallId: call.id, content: outcome.content, isError: outcome.isError });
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
      if (!gone()) {
        this.running = false;
        this.stopRequested = false;
        this.answer(false);
        this.save();
        if (this.resetPending) {
          this.resetPending = false;
          this.sync();
        }
      }
    }
  }
}

export const assistant = new AssistantSession();
store.onLeave(() => assistant.discard());
