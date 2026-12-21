# 0004. Rules held in memory, spread by polling a fingerprint

## Context
Every check needs the rule for its route. Reading PostgreSQL for each check would put the database on the hot path and make a database outage a limiter outage. Rules change rarely, and two API instances must agree on them quickly.

## Options
1. Read the rule from PostgreSQL on every check.
2. Cache each rule for a time (TTL): simple, but a change takes up to a whole TTL to appear and a deleted rule lives on.
3. Keep every rule in memory and refresh it by polling a cheap fingerprint of the table.
4. Push changes with LISTEN/NOTIFY, etcd or NATS: fast, but another moving part, and it needs a fallback when a message is lost.

## Decision
Option 3. Each instance asks the database once a second for `count(*)` and `max(updated_at)` of the rules table. Only when that fingerprint changes does it read all the rules. An instance that writes a rule reloads immediately, so the writer never waits. A change is therefore visible everywhere within about a second, and an idle system costs two tiny queries a second.

If the database cannot be reached, the last good rules stay in use and the instance reports `stale` in its health answer. If the rules have never been loaded, a built-in fallback rule equal to the `default` rule applies. The `default` rule has the pattern `*` and cannot be deleted, so a route always has a rule.

Rule matching: the most specific pattern wins. An exact path beats a prefix, a longer prefix beats a shorter one, and `*` is the last resort. Equally specific rules are ordered by name, so the answer never depends on the order of a list. A rule's identity is its name: a second `POST` with the same name updates the rule and keeps its id, so repeating the request is harmless.

A request through the gateway may be retried by Traefik on a connection error. A request that was processed but whose answer was lost is then counted twice. That can only make the limit stricter by one token, never looser, which is the safe direction. Retry is kept so that a failing instance does not surface as errors during the two seconds before its health check removes it.

## Cost of this decision
A rule change takes up to a second to reach another instance, and during that second two instances may enforce different limits. Deleting a rule leaves its buckets in Valkey until they expire, which is harmless. `count(*)` on the rules table is linear in the number of rules, which is fine at the 10,000 rules assumed in [capacity](../capacity.md) and not at millions.
