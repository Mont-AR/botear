import { api, ApiError, auth } from './api';
import { REAL_API } from './config';
import type { Flow, Snapshot } from './types';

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
  /** Las pantallas se muestran recién con `ready`, así que siempre tiene datos. */
  data = $state.raw<Snapshot>(null!);
  toasts = $state<Toast[]>([]);
  private leaving: (() => void)[] = [];

  /** Lo que hay que borrar de la pestaña cuando la persona sale (el asistente). */
  onLeave(fn: () => void): void {
    this.leaving.push(fn);
  }

  /** Vuelve a la pantalla de inicio de sesión y borra lo que quedó de la sesión anterior. */
  leave(): void {
    this.ready = false;
    this.screen = 'login';
    for (const fn of this.leaving) fn();
  }

  async init(): Promise<void> {
    if (REAL_API) return this.initReal();
    await this.refresh();
    this.ready = true;
    this.screen = 'app';
  }

  private async initReal(): Promise<void> {
    this.screen = 'loading';
    try {
      const status = await auth.status();
      if (status.needsSetup) {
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
    await this.refresh();
    this.ready = true;
    this.screen = 'app';
  }

  async signOut(): Promise<void> {
    try {
      await auth.logout();
    } finally {
      this.leave();
    }
  }

  async refresh(): Promise<void> {
    this.data = await api.snapshot();
  }

  /**
   * Refresca sin mostrar errores, para después de una acción que ya salió bien o mal por su
   * cuenta. Devuelve si pudo; si la sesión venció, vuelve al inicio de sesión.
   */
  async refreshQuietly(): Promise<boolean> {
    try {
      await this.refresh();
      return true;
    } catch (error) {
      if (error instanceof ApiError && error.code === 'unauthorized') this.leave();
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
    const flowOptions = this.data.flowOptions.some((item) => item.id === flow.id)
      ? this.data.flowOptions.map((item) => (item.id === flow.id ? { ...item, ...option } : item))
      : [...this.data.flowOptions, option];
    this.data = { ...this.data, flows, flowOptions };
  }

  async resetDemo(): Promise<void> {
    await api.demo.reset();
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
    try {
      const result = await action();
      await this.refresh();
      if (success) this.notify(success);
      return result;
    } catch (error) {
      this.fail(error);
      return undefined;
    }
  }

  /** Muestra el error de una acción; si la sesión venció, vuelve al inicio de sesión. */
  fail(error: unknown): void {
    if (error instanceof ApiError && error.code === 'unauthorized') this.leave();
    this.notify(error instanceof ApiError ? error.message : 'Something went wrong. Please try again.', 'error');
  }
}

export const store = new Store();
