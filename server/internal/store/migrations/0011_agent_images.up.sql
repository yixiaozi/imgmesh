CREATE TABLE agent_images (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id text NOT NULL,
    content_type text NOT NULL,
    bytes bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_images_type CHECK (content_type IN ('image/png', 'image/jpeg', 'image/webp')),
    CONSTRAINT agent_images_size CHECK (octet_length(bytes) BETWEEN 1 AND 1572864)
);

ALTER TABLE agent_messages
    ADD COLUMN image_ids text[] NOT NULL DEFAULT '{}';

CREATE INDEX agent_images_created ON agent_images (created_at DESC);
