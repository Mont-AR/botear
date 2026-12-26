/** El pedido de una app que quiere usar Botear por OAuth (el MCP). */
export interface AuthorizeRequest {
  responseType: string;
  clientId: string;
  redirectUri: string;
  codeChallenge: string;
  codeChallengeMethod: string;
  state: string;
  scope: string;
  resource: string;
}

/** Lo que el servidor dice del pedido: qué app es y a qué sitio se vuelve. */
export interface AuthorizeInfo {
  clientName: string;
  redirectHost: string;
}

/** Una app conectada por OAuth, sin sus tokens. */
export interface ConnectedApp {
  id: string;
  name: string;
  createdAt: string;
  lastUsedAt: string | null;
}

/**
 * Lee el pedido de `#/authorize?…`, adonde el gateway manda desde /oauth/authorize. Sin
 * client_id ni redirect_uri no es un pedido: devuelve null. El servidor valida todo lo demás.
 */
export function parseAuthorizeHash(hash: string): AuthorizeRequest | null {
  const at = hash.indexOf('?');
  if (at < 0) return null;
  const query = new URLSearchParams(hash.slice(at + 1));
  const get = (key: string) => query.get(key) ?? '';
  const request: AuthorizeRequest = {
    responseType: get('response_type'),
    clientId: get('client_id'),
    redirectUri: get('redirect_uri'),
    codeChallenge: get('code_challenge'),
    codeChallengeMethod: get('code_challenge_method'),
    state: get('state'),
    scope: get('scope'),
    resource: get('resource'),
  };
  return request.clientId && request.redirectUri ? request : null;
}

/** La pantalla de aprobar: `#/authorize?…`, con lo que venga después del `?`. */
export const isAuthorizeRoute = (firstSegment: string | undefined): boolean =>
  (firstSegment ?? '').split('?')[0] === 'authorize';
