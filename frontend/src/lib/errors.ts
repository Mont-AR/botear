// Error de la API, con el mismo código que devuelven los servicios. Lo usan el backend simulado y el real.
export class ApiError extends Error {
  constructor(
    readonly code: 'forbidden' | 'not_found' | 'invalid' | 'conflict' | 'unauthorized' | 'unavailable',
    message: string,
  ) {
    super(message);
  }
}
