CREATE TABLE conversations (
    id              text PRIMARY KEY,
    org_id          text NOT NULL,
    -- Bot del schema bots. Sin clave foránea: cada servicio es dueño de su schema.
    bot_id          text NOT NULL,
    -- A dónde responder, según el conector (en Telegram, el chat).
    contact_id      text NOT NULL,
    contact_name    text NOT NULL DEFAULT '',
    contact_handle  text NOT NULL DEFAULT '',
    current_node    text,
    variables       jsonb NOT NULL DEFAULT '{}',
    handled_by      text NOT NULL DEFAULT 'bot' CHECK (handled_by IN ('bot', 'waiting', 'agent')),
    assigned_to     text,
    last_inbound_at timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (bot_id, contact_id)
);

CREATE INDEX conversations_org_idx ON conversations (org_id, updated_at DESC);

CREATE TABLE messages (
    id              text PRIMARY KEY,
    conversation_id text NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    bot_id          text NOT NULL,
    direction       text NOT NULL CHECK (direction IN ('in', 'out')),
    author_kind     text NOT NULL CHECK (author_kind IN ('contact', 'bot', 'human')),
    author_user_id  text,
    author_name     text,
    body            text NOT NULL,
    status          text CHECK (status IN ('delivered', 'read', 'failed')),
    error           text,
    -- Id del mensaje en el servicio. Descarta webhooks y consultas repetidas.
    external_id     text,
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE UNIQUE INDEX messages_external_idx ON messages (bot_id, external_id) WHERE external_id IS NOT NULL;
CREATE INDEX messages_conversation_idx ON messages (conversation_id, created_at);

-- Último cursor de cada bot en modo consulta. Lo entiende solo el conector.
CREATE TABLE poll_cursors (
    bot_id     text PRIMARY KEY,
    cursor     text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
