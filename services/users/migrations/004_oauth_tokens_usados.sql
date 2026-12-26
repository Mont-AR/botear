-- Los tokens de renovación ya usados de cada conexión, no solo el último: si vuelve a llegar cualquiera, alguien
-- más lo tiene y se corta. Con la sal se repite la misma respuesta a una app que reintenta enseguida.
CREATE TABLE oauth_used_refresh_tokens (
  token_hash bytea PRIMARY KEY,
  grant_id text NOT NULL REFERENCES oauth_grants (id) ON DELETE CASCADE,
  salt bytea NOT NULL,
  used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX oauth_used_refresh_tokens_grant ON oauth_used_refresh_tokens (grant_id);

INSERT INTO oauth_used_refresh_tokens (token_hash, grant_id, salt, used_at)
SELECT previous_refresh_hash, id, '', COALESCE(rotated_at, now()) FROM oauth_grants WHERE previous_refresh_hash IS NOT NULL;

ALTER TABLE oauth_grants DROP COLUMN previous_refresh_hash, DROP COLUMN rotated_at;
