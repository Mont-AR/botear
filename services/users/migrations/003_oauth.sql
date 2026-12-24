-- OAuth para el MCP (pkg/svc/oauth): OpenCode, Claude Code, ChatGPT y otros se registran solos (clientes públicos,
-- sin secreto) y la persona aprueba en Botear. Se guarda solo el hash de cada código y token.
CREATE TABLE oauth_clients (
  id text PRIMARY KEY,
  name text NOT NULL,
  redirect_uris text[] NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz
);

-- Una conexión aprobada: una por app, persona y organización. El token de acceso dura poco; el de
-- renovación rota en cada uso, y si vuelve a llegar el anterior se corta la conexión.
CREATE TABLE oauth_grants (
  id text PRIMARY KEY,
  client_id text NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
  user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  org_id text NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  scope text NOT NULL,
  resource text NOT NULL DEFAULT '',
  access_hash bytea NOT NULL UNIQUE,
  access_expires_at timestamptz NOT NULL,
  refresh_hash bytea NOT NULL UNIQUE,
  previous_refresh_hash bytea UNIQUE,
  -- Cuándo rotó el token de renovación: el anterior se acepta un rato más, por si la respuesta se
  -- perdió y la app reintenta.
  rotated_at timestamptz,
  refresh_expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  UNIQUE (client_id, user_id, org_id)
);
CREATE INDEX oauth_grants_user_org ON oauth_grants (user_id, org_id);

-- Códigos de autorización: un solo uso y pocos minutos. Si se usa dos veces, se corta la conexión
-- que salió del primero.
CREATE TABLE oauth_codes (
  code_hash bytea PRIMARY KEY,
  client_id text NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
  user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  org_id text NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  redirect_uri text NOT NULL,
  code_challenge text NOT NULL,
  scope text NOT NULL,
  resource text NOT NULL DEFAULT '',
  expires_at timestamptz NOT NULL,
  used_at timestamptz,
  grant_id text
);
