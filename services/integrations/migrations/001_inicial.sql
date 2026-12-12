CREATE TABLE api_connections (
    id          text PRIMARY KEY,
    org_id      text NOT NULL,
    name        text NOT NULL,
    base_url    text NOT NULL,
    -- Encabezado donde va el secreto, por ejemplo Authorization. Vacío: sin secreto.
    auth_header text NOT NULL DEFAULT '',
    -- Secreto cifrado con AES-256-GCM (nonce + texto cifrado). Nunca se devuelve.
    secret      bytea,
    -- Catálogo de endpoints que arma el editor. Solo ayuda a armar los pasos: no limita las llamadas.
    endpoints   jsonb NOT NULL DEFAULT '[]',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX api_connections_org_idx ON api_connections (org_id, created_at);
