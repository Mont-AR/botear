CREATE TABLE bots (
    id            text PRIMARY KEY,
    org_id        text NOT NULL,
    name          text NOT NULL,
    -- Id del conector, por ejemplo telegram.
    service       text NOT NULL,
    -- Flujo del schema flows. Sin clave foránea: cada servicio es dueño de su schema.
    flow_id       text NOT NULL,
    status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused')),
    conn_values   jsonb NOT NULL DEFAULT '{}',
    -- Secretos cifrados con AES-256-GCM (nonce + texto cifrado). Nunca se devuelven.
    conn_secrets  bytea,
    secrets_set   text[] NOT NULL DEFAULT '{}',
    webhook_token text NOT NULL,
    conn_status   text NOT NULL DEFAULT 'not_configured' CHECK (conn_status IN ('not_configured', 'untested', 'connected')),
    conn_mode     text CHECK (conn_mode IN ('webhook', 'polling')),
    address       text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bots_org_idx ON bots (org_id, created_at);
CREATE INDEX bots_flow_idx ON bots (org_id, flow_id);
