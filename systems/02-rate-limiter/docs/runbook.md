# Runbook

Commands assume `LAB_SYSTEM=02` is set (`set LAB_SYSTEM=02` on Windows), so that `lab` runs this system.

| Symptom | Check | Action |
| --- | --- | --- |
| `lab` fails to start | `lab logs` | If port 8080 is taken, set `LAB_PORT=8081`. Only one system runs at a time: `lab down` the other first |
| Responses carry `X-RateLimit-Bypass: true` | `lab status`: cache down? | Valkey is unreachable and the rule fails open, so limits are not enforced. `lab heal` if a fault was injected, else `lab start valkey` |
| 503 on `/api/check` or `/gw/...` | Body says the rule fails closed | Valkey is unreachable and the rule fails closed on purpose. Same action as above |
| 503 on creating or listing rules | `lab status`: database down? | `lab heal`, or `lab start postgres`. Checks keep working from the rules in memory |
| "may be out of date" next to the rules count, or `rules.stale` in `/api/health` | `GET /api/health` on each instance | The instance cannot reach the database and uses its last rules. It recovers within a second of the database returning |
| A new rule is not applied yet | `GET /api/health`: compare `rules.version` between answers | Instances poll once a second. If `version` never changes on one instance, restart it: `lab stop api-1`, `lab start api-1` |
| Unexpected 429s | `GET /api/rules`, and the `X-RateLimit-Rule` header | Another rule matched than you expected: the most specific route wins. Or every client shares one address: behind Docker Desktop all clients may look like one `ip` |
| Unexpected 400 "send a valid X-Api-Key header" | The rule's key type | The rule limits per `api_key` and the request has no `X-Api-Key` |
| 502 or 504 on `/gw/...` | `lab status`: upstream | The protected service is down or slow. Checks and rules are unaffected: `lab start upstream` |
| One instance down | `lab logs api-1` | `lab start api-1`. Traefik uses the other meanwhile |
| Valkey memory grows | `valkey-cli info memory`, `dbsize` | Buckets expire when they would be full. A growth that does not level off means keys without a TTL: look for keys outside the `rl:` prefix |
