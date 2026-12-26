// Cómo conectar un harness (OpenCode, Claude Code, Gemini CLI, Codex, Cursor y otros) al servidor MCP
// de Botear: entrando con la cuenta en el navegador o con un token personal.

export interface McpClient {
  id: string;
  name: string;
  /** Dónde va el texto. */
  where: string;
  text: string;
  /** Cómo entrar con la cuenta después. Solo sin token. */
  then?: string;
}

export const TOKEN_PLACEHOLDER = '<your-botear-token>';

/** La URL del servidor MCP de esta instalación. */
export function mcpUrl(origin: string): string {
  return `${origin.replace(/\/+$/, '')}/mcp`;
}

const json = (value: unknown) => JSON.stringify(value, null, 2);

/** El texto para conectar cada harness, que después abre el navegador para entrar con la cuenta. */
export function mcpSignIn(url: string): McpClient[] {
  return [
    {
      id: 'claude-code',
      name: 'Claude Code',
      where: 'Run it in a terminal.',
      text: `claude mcp add --transport http botear ${url}`,
      then: 'Then open Claude Code, run /mcp, choose botear and sign in.',
    },
    {
      id: 'opencode',
      name: 'OpenCode',
      where: 'Run it in a terminal.',
      text: `opencode mcp add botear --url ${url} --global\nopencode mcp auth botear`,
      then: "The second command starts the sign-in. If your browser doesn't open, use the link it shows. You can also sign in from OpenCode with /mcps.",
    },
    {
      id: 'gemini',
      name: 'Gemini CLI',
      where: 'Add it to ~/.gemini/settings.json.',
      text: json({ mcpServers: { botear: { httpUrl: url } } }),
      then: 'Then open Gemini CLI and run /mcp auth botear.',
    },
    {
      id: 'codex',
      name: 'Codex',
      where: 'Add it to ~/.codex/config.toml.',
      text: `[mcp_servers.botear]\nurl = "${url}"`,
      then: 'Then run codex mcp login botear in a terminal.',
    },
    {
      id: 'other',
      name: 'Cursor and others',
      where: 'Add it to the MCP settings file of your tool, for example .cursor/mcp.json.',
      text: json({ mcpServers: { botear: { url } } }),
      then: 'Your tool then asks you to sign in. If it has no such option, use a token.',
    },
  ];
}

/** El texto para conectar cada harness con un token. Sin token se usa un marcador para reemplazar. */
export function mcpClients(url: string, token = TOKEN_PLACEHOLDER): McpClient[] {
  const header = `Bearer ${token}`;
  return [
    {
      id: 'claude-code',
      name: 'Claude Code',
      where: 'Run it in a terminal.',
      text: `claude mcp add --transport http botear ${url} --header "Authorization: ${header}"`,
    },
    {
      id: 'opencode',
      name: 'OpenCode',
      where: 'Run it in a terminal.',
      text: `opencode mcp add botear --url ${url} --header "Authorization=${header}" --global`,
    },
    {
      id: 'gemini',
      name: 'Gemini CLI',
      where: 'Add it to ~/.gemini/settings.json.',
      text: json({ mcpServers: { botear: { httpUrl: url, headers: { Authorization: header } } } }),
    },
    {
      id: 'codex',
      name: 'Codex',
      where: 'Add it to ~/.codex/config.toml, and set BOTEAR_TOKEN to your token where Codex runs.',
      text: `[mcp_servers.botear]\nurl = "${url}"\nbearer_token_env_var = "BOTEAR_TOKEN"`,
    },
    {
      id: 'other',
      name: 'Cursor and others',
      where: 'Add it to the MCP settings file of your tool, for example .cursor/mcp.json.',
      text: json({ mcpServers: { botear: { url, headers: { Authorization: header } } } }),
    },
  ];
}

/** Cuánto dura un token. 0 es sin vencimiento. */
export const TOKEN_DAYS = [
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
  { value: '365', label: '1 year' },
  { value: '0', label: 'Never' },
];
