const parse = () => location.hash.replace(/^#\/?/, '').split('/').filter(Boolean);

class Router {
  segments = $state<string[]>(parse());
  /** Antes de cambiar de pantalla: si devuelve `false`, se queda en la que está. */
  guard: (() => boolean) | null = null;
  private hash = location.hash;

  constructor() {
    window.addEventListener('hashchange', () => {
      if (location.hash === this.hash) return;
      if (this.guard && !this.guard()) {
        history.replaceState(null, '', this.hash || '#/');
        return;
      }
      this.hash = location.hash;
      this.segments = parse();
    });
  }

  go(path: string): void {
    location.hash = path;
  }
}

export const router = new Router();
