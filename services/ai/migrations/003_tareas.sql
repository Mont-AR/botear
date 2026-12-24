-- Qué conexión hace cada tarea. Una tarea sin fila usa la del asistente.
CREATE TABLE ai_tasks (
    org_id        text NOT NULL,
    -- assistant, flows, setup o replies.
    task          text NOT NULL,
    connection_id text NOT NULL REFERENCES ai_connections (id) ON DELETE CASCADE,
    PRIMARY KEY (org_id, task)
);
