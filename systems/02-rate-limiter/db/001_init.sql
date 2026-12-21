CREATE TABLE IF NOT EXISTS rules (
  id            text PRIMARY KEY,
  name          text NOT NULL UNIQUE,
  key_type      text NOT NULL CHECK (key_type IN ('ip', 'api_key', 'route')),
  route_pattern text NOT NULL,
  capacity      integer NOT NULL CHECK (capacity > 0),
  refill_per_s  integer NOT NULL CHECK (refill_per_s > 0),
  fail_mode     text NOT NULL DEFAULT 'open' CHECK (fail_mode IN ('open', 'closed')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS rules_route_pattern ON rules (route_pattern);
