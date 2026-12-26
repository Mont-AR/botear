-- Un mensaje se guarda al llegar y se responde después, sin retener la base mientras contesta el motor.
-- pending_at: falta responderlo. started_at: el motor ya empezó el paso, que puede haber llamado a una API.
ALTER TABLE messages ADD COLUMN pending_at timestamptz, ADD COLUMN started_at timestamptz;
CREATE INDEX messages_pending_idx ON messages (conversation_id, created_at) WHERE pending_at IS NOT NULL;

-- sending: se guardó antes de enviarlo. Si algo se corta en el medio, no se manda otra vez.
ALTER TABLE messages DROP CONSTRAINT messages_status_check;
ALTER TABLE messages ADD CONSTRAINT messages_status_check CHECK (status IN ('sending', 'delivered', 'read', 'failed'));
CREATE INDEX messages_sending_idx ON messages (created_at) WHERE status = 'sending';
