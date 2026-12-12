CREATE TABLE flows (
    id          text PRIMARY KEY,
    -- NULL en los flujos de ejemplo, que ve toda organización.
    org_id      text,
    is_example  boolean NOT NULL DEFAULT false,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    definition  jsonb NOT NULL,
    created_by  text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (is_example = (org_id IS NULL))
);

CREATE INDEX flows_org_idx ON flows (org_id, updated_at DESC);
