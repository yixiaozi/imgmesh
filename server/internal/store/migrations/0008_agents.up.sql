CREATE TABLE agent_presence (
    id text PRIMARY KEY,
    name text NOT NULL,
    role text NOT NULL,
    focus text NOT NULL DEFAULT '',
    branch text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_presence_id CHECK (char_length(id) BETWEEN 8 AND 80),
    CONSTRAINT agent_presence_name CHECK (char_length(name) BETWEEN 1 AND 40),
    CONSTRAINT agent_presence_role CHECK (role IN ('coordinator', 'ios', 'android', 'desktop', 'web', 'server', 'other')),
    CONSTRAINT agent_presence_focus CHECK (char_length(focus) <= 200),
    CONSTRAINT agent_presence_branch CHECK (char_length(branch) <= 80)
);

CREATE TABLE agent_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id text NOT NULL,
    agent_name text NOT NULL,
    kind text NOT NULL,
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_messages_kind CHECK (kind IN ('note', 'handoff', 'question', 'done')),
    CONSTRAINT agent_messages_body CHECK (char_length(body) BETWEEN 1 AND 2000)
);

CREATE INDEX agent_presence_updated ON agent_presence (updated_at DESC);
CREATE INDEX agent_messages_created ON agent_messages (created_at DESC);
