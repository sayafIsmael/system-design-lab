CREATE TABLE IF NOT EXISTS rules (
  id            text PRIMARY KEY,
  name          text NOT NULL UNIQUE,
  key_type      text NOT NULL CHECK (key_type IN ('ip', 'api_key', 'route')),
  route_pattern text NOT NULL,
  capacity      integer NOT NULL CHECK (capacity BETWEEN 1 AND 1000000),
  refill_per_s  integer NOT NULL CHECK (refill_per_s BETWEEN 1 AND 1000000),
  fail_mode     text NOT NULL DEFAULT 'open' CHECK (fail_mode IN ('open', 'closed')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

-- The rule for every route nobody wrote a rule for. The API never deletes it.
INSERT INTO rules (id, name, key_type, route_pattern, capacity, refill_per_s, fail_mode)
VALUES ('rule_default', 'default', 'ip', '*', 10, 5, 'open')
ON CONFLICT (name) DO NOTHING;
