ALTER TABLE agent_messages
    ADD COLUMN reply_to uuid REFERENCES agent_messages(id) ON DELETE SET NULL;

CREATE INDEX agent_messages_reply_to ON agent_messages (reply_to, created_at);
