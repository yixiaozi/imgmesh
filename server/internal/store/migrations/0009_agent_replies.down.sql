DROP INDEX IF EXISTS agent_messages_reply_to;
ALTER TABLE agent_messages DROP COLUMN IF EXISTS reply_to;
