import { describe, expect, it } from 'vitest';
import { isAuthorizeRoute, parseAuthorizeHash } from './oauth';

describe('pantalla de aprobar una app', () => {
  it('lee el pedido del hash, con barras y caracteres codificados', () => {
    const hash =
      '#/authorize?response_type=code&client_id=cli_1&redirect_uri=https%3A%2F%2Fclaude.ai%2Fapi%2Fmcp%2Fauth_callback' +
      '&code_challenge=abc&code_challenge_method=S256&state=a%2Fb%3Dc&scope=mcp&resource=https%3A%2F%2Fbotear.example%2Fmcp';
    expect(parseAuthorizeHash(hash)).toEqual({
      responseType: 'code',
      clientId: 'cli_1',
      redirectUri: 'https://claude.ai/api/mcp/auth_callback',
      codeChallenge: 'abc',
      codeChallengeMethod: 'S256',
      state: 'a/b=c',
      scope: 'mcp',
      resource: 'https://botear.example/mcp',
    });
  });

  it('sin app o sin vuelta no hay pedido', () => {
    expect(parseAuthorizeHash('#/authorize')).toBeNull();
    expect(parseAuthorizeHash('#/authorize?client_id=cli_1')).toBeNull();
    expect(parseAuthorizeHash('#/authorize?redirect_uri=https%3A%2F%2Fa.example')).toBeNull();
  });

  it('reconoce la ruta aunque traiga parámetros', () => {
    expect(isAuthorizeRoute('authorize?client_id=x')).toBe(true);
    expect(isAuthorizeRoute('authorize')).toBe(true);
    expect(isAuthorizeRoute('authorizer')).toBe(false);
    expect(isAuthorizeRoute(undefined)).toBe(false);
  });
});
