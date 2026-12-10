CREATE SEQUENCE IF NOT EXISTS link_seq;

CREATE TABLE IF NOT EXISTS links (
  code        text PRIMARY KEY,
  url         text NOT NULL,
  expires_at  timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS links_created_at ON links (created_at DESC);

-- event_id is the stream entry id, so redelivery cannot count a click twice.
CREATE TABLE IF NOT EXISTS clicks (
  event_id    text PRIMARY KEY,
  code        text NOT NULL,
  clicked_at  timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS clicks_code ON clicks (code);
