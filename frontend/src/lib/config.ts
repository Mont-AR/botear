/** `real` usa los servicios de Botear a través del gateway; si no, el backend simulado del navegador. */
export const REAL_API = import.meta.env.VITE_API_MODE === 'real';
