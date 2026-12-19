CREATE TABLE agent_progress (
    agent_id text PRIMARY KEY REFERENCES agent_presence(id) ON DELETE CASCADE,
    status text NOT NULL,
    done text NOT NULL DEFAULT '',
    todo text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_progress_status CHECK (char_length(status) BETWEEN 1 AND 200),
    CONSTRAINT agent_progress_done CHECK (char_length(done) <= 2000),
    CONSTRAINT agent_progress_todo CHECK (char_length(todo) <= 2000)
);

CREATE INDEX agent_progress_updated ON agent_progress (updated_at DESC);
