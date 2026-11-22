import { api, ApiError, setDemoUser } from './api';
import { roleCanOnBot, roleHas } from './permissions';
import { OWNER_ROLE } from './types';
import type { Permission, Snapshot, User } from './types';

const USER_KEY = 'botear-demo-user';

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // La preferencia solo dura mientras la página esté abierta.
  }
}

export interface Toast {
  id: number;
  kind: 'ok' | 'error';
  text: string;
}

class Store {
  ready = $state(false);
  /** Las pantallas se muestran recién con `ready`, así que siempre tiene datos. */
  data = $state.raw<Snapshot>(null!);
  toasts = $state<Toast[]>([]);

  get isOwner(): boolean {
    return this.data.user.role === OWNER_ROLE;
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
    setDemoUser(read(USER_KEY) ?? 'u-ana');
    try {
      await this.refresh();
    } catch {
      // El usuario guardado ya no existe.
      setDemoUser('u-ana');
      await this.refresh();
    }
    this.ready = true;
  }

  async refresh(): Promise<void> {
    this.data = await api.snapshot();
  }

  async switchUser(id: string): Promise<void> {
    setDemoUser(id);
    write(USER_KEY, id);
    await this.refresh();
  }

  async resetDemo(): Promise<void> {
    await api.demo.reset();
    await this.switchUser('u-ana');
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
      this.notify(error instanceof ApiError ? error.message : 'Something went wrong. Please try again.', 'error');
      return undefined;
    }
  }
}

export const store = new Store();
