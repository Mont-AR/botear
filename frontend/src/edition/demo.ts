import type { MockDb } from '../lib/mock/seed';

/** Separa los datos de demostración de cada edición en el mismo navegador. */
export const DEMO_ID = 'local';

/** La demo local tiene una sola persona: no agrega nada. */
export function extendSeed(_db: MockDb): void {}
