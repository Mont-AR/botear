const parse = () => location.hash.replace(/^#\/?/, '').split('/').filter(Boolean);

class Router {
  segments = $state<string[]>(parse());

  constructor() {
    window.addEventListener('hashchange', () => {
      this.segments = parse();
    });
  }

  go(path: string): void {
    location.hash = path;
  }
}

export const router = new Router();
