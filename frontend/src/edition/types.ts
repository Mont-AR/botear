import type { Component } from 'svelte';

/** Una página propia de la edición dentro de `#/organization/…`, con su entrada en el menú. */
export interface EditionPage {
  id: string;
  label: string;
  icon: Component<{ size?: number }>;
  component: Component;
}

/** Una pantalla fuera del menú. */
export type EditionScreen =
  /** `#/<route>/<token>`, sin sesión: el enlace de un correo. */
  | { route: string; needsSession: false; component: Component<{ token: string }> }
  /** `#/<route>?…`: espera a que la persona entre y después se muestra. */
  | { route: string; needsSession: true; component: Component };

/**
 * Lo que cambia entre una versión de Botear y otra en la interfaz: las cuentas. Todo lo demás es
 * común. La edición local está en esta carpeta; otra se elige con el alias `$edition` de Vite.
 */
export interface Edition {
  /** Cómo se llaman los datos de la cuenta: un negocio de una sola persona o una organización con equipo. */
  words: {
    /** El grupo del menú con los ajustes. */
    group: string;
    settings: { label: string; title: string; description: string; name: string; owner: string };
  };
  /** Crear la cuenta, iniciar sesión y avisar que el servidor no responde. */
  Welcome: Component<{ mode: 'setup' | 'login' | 'offline' }>;
  screens: EditionScreen[];
  pages: EditionPage[];
  /** Quién entró, al pie del menú. Sin él, se muestra el nombre. */
  Account?: Component;
  /** Las organizaciones de la persona, para elegir cuál usa una app que se conecta. Sin él, hay una sola. */
  organizations?: () => Promise<{ id: string; name: string; current: boolean }[]>;
}
