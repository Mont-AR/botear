import { api, ApiError, auth, DEFAULT_DEMO_USER, setDemoUser } from './api';
import type { SetupStatus } from './api';
import { REAL_API } from './config';
import { roleCanOnBot, roleHas } from './permissions';
import { OWNER_ROLE } from './types';
import type { Flow, Permission, Snapshot, User } from './types';

export interface Toast {
  id: number;
  kind: 'ok' | 'error';
  text: string;
}

/** Qué se muestra: la app, crear la cuenta local, iniciar sesión o que Botear no responde. */
export type Screen = 'loading' | 'app' | 'setup' | 'login' | 'offline';

class Store {
  ready = $state(false);
  screen = $state<Screen>('loading');
  /** Lo que dijo el servidor al arrancar. `null` en la demo o si todavía no respondió. */
  status = $state<SetupStatus | null>(null);
  /** Las pantallas se muestran recién con `ready`, así que siempre tiene datos. */
  data = $state.raw<Snapshot>(null!);
  toasts = $state<Toast[]>([]);
  private leaving: (() => void)[] = [];
  private entering: (() => Promise<void>)[] = [];
  /** Cambia cada vez que termina una sesión: lo que se pidió en la anterior ya no vale. */
  private session = 0;
  private asked = 0;
  private shown = 0;

  /** Lo que hay que borrar de la pestaña cuando la persona sale (el asistente). */
  onLeave(fn: () => void): void {
    this.leaving.push(fn);
  }

  /** Lo que una edición carga al entrar, además de los datos comunes. */
  onEnter(fn: () => Promise<void>): void {
    this.entering.push(fn);
  }

  /** Vuelve a la pantalla de inicio de sesión y borra lo que quedó de la sesión anterior. */
  leave(): void {
    this.clearSession();
    this.screen = 'login';
  }

  /** Borra de la pestaña lo de la sesión que termina. */
  clearSession(): void {
    this.ready = false;
    this.session += 1;
    for (const fn of this.leaving) fn();
  }

  get isOwner(): boolean {
    return this.data.user.role === OWNER_ROLE;
  }

  /** Si hay más de una persona. Con una sola, la interfaz le habla a ella y no muestra a quién se asigna. */
  get hasTeam(): boolean {
    return this.data.members.length > 1;
  }

  can(permission: Permission): boolean {
    return roleHas(this.data.roles, this.data.user.role, permission);
  }

  /** Para conversaciones: si puede hacerlo en ese bot. `can` solo dice si puede en alguno. */
  canOnBot(permission: Permission, botId: string): boolean {
    return roleCanOnBot(this.data.roles, this.data.user.role, permission, botId);
  }

  /** A quién se le puede asignar una conversación de ese bot: quienes pueden responderla. */
  agentsFor(botId: string): User[] {
    return this.data.members.filter((member) => roleCanOnBot(this.data.roles, member.role, 'conversations.create', botId));
  }

  async init(): Promise<void> {
    if (REAL_API) return this.initReal();
    try {
      await this.refresh();
    } catch {
      // La persona elegida ya no existe.
      setDemoUser(DEFAULT_DEMO_USER);
      await this.refresh();
    }
    this.ready = true;
    this.screen = 'app';
  }

  private async initReal(): Promise<void> {
    this.screen = 'loading';
    try {
      this.status = await auth.status();
      if (this.status.needsSetup) {
        this.screen = 'setup';
        return;
      }
      await this.enter();
    } catch (error) {
      this.screen = error instanceof ApiError && error.code === 'unauthorized' ? 'login' : 'offline';
    }
  }

  /** Después de crear la cuenta o iniciar sesión. */
  async enter(): Promise<void> {
    const session = this.session;
    await this.refresh();
    if (session !== this.session) return;
    this.ready = true;
    this.screen = 'app';
    for (const fn of this.entering) await fn();
  }

  async signOut(): Promise<void> {
    try {
      await auth.logout();
    } finally {
      this.leave();
    }
  }

  /** Lee todo de nuevo. Si mientras tanto llegó una lectura más nueva o cambió la sesión, no la pisa. */
  async refresh(): Promise<void> {
    const session = this.session;
    const turn = ++this.asked;
    const data = await api.snapshot();
    if (session !== this.session || turn < this.shown) return;
    this.shown = turn;
    this.data = data;
  }

  /**
   * Refresca sin mostrar errores, para después de una acción que ya salió bien o mal por su
   * cuenta. Devuelve si pudo; si la sesión venció, vuelve al inicio de sesión.
   */
  async refreshQuietly(): Promise<boolean> {
    const session = this.session;
    try {
      await this.refresh();
      return true;
    } catch (error) {
      if (session === this.session && error instanceof ApiError && error.code === 'unauthorized') this.leave();
      return false;
    }
  }

  /**
   * Pone un flujo recién guardado en los datos, sin esperar al refresco: lo reemplaza salvo que
   * ya haya uno más nuevo. Con `add` (recién creado) lo agrega si no está.
   */
  putFlow(flow: Flow, add = false): void {
    if (!this.data) return;
    const known = this.data.flows.some((item) => item.id === flow.id);
    if (!known && !add) return;
    const flows = known
      ? this.data.flows.map((item) => (item.id === flow.id && item.updatedAt <= flow.updatedAt ? flow : item))
      : [...this.data.flows, flow];
    const shown = flows.find((item) => item.id === flow.id)!;
    const option = { id: shown.id, name: shown.name };
    // Sin bots.view el servidor no manda las opciones de flujos para los bots: no las inventamos acá.
    const flowOptions = !this.can('bots.view')
      ? this.data.flowOptions
      : this.data.flowOptions.some((item) => item.id === flow.id)
        ? this.data.flowOptions.map((item) => (item.id === flow.id ? { ...item, ...option } : item))
        : [...this.data.flowOptions, option];
    this.data = { ...this.data, flows, flowOptions };
  }

  async resetDemo(): Promise<void> {
    await api.demo.reset();
    setDemoUser(DEFAULT_DEMO_USER);
    await this.refresh();
    this.notify('Demo data was reset.');
  }

  notify(text: string, kind: Toast['kind'] = 'ok'): void {
    const id = Date.now() + Math.random();
    this.toasts.push({ id, kind, text });
    setTimeout(() => {
      this.toasts = this.toasts.filter((toast) => toast.id !== id);
    }, 4500);
  }

  /** Ejecuta una acción, refresca los datos y muestra el error si falla. */
  async run<T>(action: () => Promise<T>, success?: string): Promise<T | undefined> {
    let result: T;
    try {
      result = await action();
    } catch (error) {
      this.fail(error);
      return undefined;
    }
    // La acción ya salió bien: si no se pueden leer los datos de nuevo, no falló.
    await this.refreshQuietly();
    if (success) this.notify(success);
    return result;
  }

  /** Muestra el error de una acción; si la sesión venció, vuelve al inicio de sesión. */
  fail(error: unknown): void {
    if (error instanceof ApiError && error.code === 'unauthorized') this.leave();
    this.notify(error instanceof ApiError ? error.message : 'Something went wrong. Please try again.', 'error');
  }
}

export const store = new Store();
