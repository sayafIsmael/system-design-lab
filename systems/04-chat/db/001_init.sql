-- Schema for 04-chat: conversations, members with delivery/read watermarks, and ordered messages.
-- Safe to run on every startup.

CREATE TABLE IF NOT EXISTS conversations (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('dm', 'group')),
    name       TEXT NOT NULL DEFAULT '',
    dm_key     TEXT UNIQUE,
    last_seq   BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS conversation_members (
    conversation_id    TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    user_id            TEXT NOT NULL,
    last_delivered_seq BIGINT NOT NULL DEFAULT 0,
    last_read_seq      BIGINT NOT NULL DEFAULT 0,
    joined_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_conversation_members_user ON conversation_members (user_id);

CREATE TABLE IF NOT EXISTS messages (
    id              TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    seq             BIGINT NOT NULL,
    sender_id       TEXT NOT NULL,
    client_msg_id   TEXT,
    body            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (conversation_id, seq),
    UNIQUE (conversation_id, sender_id, client_msg_id)
);

-- Seed a default conversation between alice and bob for the playground.
INSERT INTO conversations (id, kind, name, dm_key, last_seq)
VALUES ('conv_alice_bob', 'dm', '', 'alice:bob', 0)
ON CONFLICT (id) DO NOTHING;

INSERT INTO conversation_members (conversation_id, user_id)
VALUES ('conv_alice_bob', 'alice'), ('conv_alice_bob', 'bob')
ON CONFLICT (conversation_id, user_id) DO NOTHING;
