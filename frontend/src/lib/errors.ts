// Error de la API, con el mismo código que devuelven los servicios. Lo usan el backend simulado y el real.
export class ApiError extends Error {
  constructor(
    readonly code: 'forbidden' | 'not_found' | 'invalid' | 'conflict' | 'unauthorized' | 'unavailable' | 'rate_limited' | 'unverified' | 'upstream',
    message: string,
  ) {
    super(message);
  }
}

/** Lo que dice el servicio de flujos cuando se guarda sobre una versión vieja. */
export const FLOW_CHANGED =
  'This flow changed since you opened it, so nothing was saved. Open it again to see the latest version.';
