CREATE TABLE ai_connections (
    id         text PRIMARY KEY,
    org_id     text NOT NULL,
    name       text NOT NULL,
    -- anthropic, openai, deepseek o lmstudio.
    provider   text NOT NULL,
    model      text NOT NULL,
    base_url   text NOT NULL,
    -- Clave de la API cifrada con AES-256-GCM (nonce + texto cifrado). Nunca se devuelve.
    secret     bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ai_connections_org_idx ON ai_connections (org_id, created_at);
