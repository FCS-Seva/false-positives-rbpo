CREATE INDEX IF NOT EXISTS tickets_queue_idx ON tickets(id DESC)
    WHERE status = 'new' AND assignee_id IS NULL;

CREATE TABLE IF NOT EXISTS ticket_messages (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES tickets(id),
    author_id bigint NOT NULL REFERENCES accounts(id),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
CREATE INDEX IF NOT EXISTS ticket_messages_ticket_idx ON ticket_messages(ticket_id, id);

CREATE TABLE IF NOT EXISTS ticket_notes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES tickets(id),
    author_id bigint NOT NULL REFERENCES accounts(id),
    body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 4000),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
CREATE INDEX IF NOT EXISTS ticket_notes_ticket_idx ON ticket_notes(ticket_id, id);

CREATE TABLE IF NOT EXISTS ticket_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES tickets(id),
    actor_id bigint NOT NULL REFERENCES accounts(id),
    action text NOT NULL CHECK (action IN ('claimed', 'closed', 'reopened')),
    version bigint NOT NULL CHECK (version > 1),
    detail text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    UNIQUE (ticket_id, version),
    CHECK ((action = 'claimed' AND detail = '') OR
           (action IN ('closed', 'reopened') AND char_length(detail) BETWEEN 1 AND 4000))
);
