import { describe, expect, it } from 'vitest';
import { mcpClients, mcpSignIn, mcpUrl, TOKEN_PLACEHOLDER } from './mcpSetup';

describe('mcpSetup', () => {
  it('arma la URL del servidor', () => {
    expect(mcpUrl('http://localhost:8080')).toBe('http://localhost:8080/mcp');
    expect(mcpUrl('https://bots.example.com/')).toBe('https://bots.example.com/mcp');
  });

  it('pone la URL y el token en cada harness', () => {
    const clients = mcpClients('http://localhost:8080/mcp', 'btr_abc');
    expect(clients.map((c) => c.id)).toEqual(['claude-code', 'opencode', 'gemini', 'codex', 'other']);
    expect(clients[0].text).toBe('claude mcp add --transport http botear http://localhost:8080/mcp --header "Authorization: Bearer btr_abc"');
    expect(JSON.parse(clients[2].text)).toEqual({
      mcpServers: { botear: { httpUrl: 'http://localhost:8080/mcp', headers: { Authorization: 'Bearer btr_abc' } } },
    });
    // Codex lee el token de una variable de entorno: no va en el archivo.
    expect(clients[3].text).not.toContain('btr_abc');
    expect(JSON.parse(clients[4].text).mcpServers.botear.url).toBe('http://localhost:8080/mcp');
  });

  it('entrando con la cuenta no hay nada que copiar: ni token ni encabezado', () => {
    const clients = mcpSignIn('http://localhost:8080/mcp');
    expect(clients.map((c) => c.id)).toEqual(mcpClients('http://localhost:8080/mcp').map((c) => c.id));
    for (const client of clients) {
      expect(client.text).toContain('http://localhost:8080/mcp');
      expect(client.text).not.toMatch(/Bearer|token/i);
      expect(client.then).toBeTruthy();
    }
  });

  it('sin token usa un marcador', () => {
    expect(mcpClients('http://x/mcp')[0].text).toContain(TOKEN_PLACEHOLDER);
  });
});
