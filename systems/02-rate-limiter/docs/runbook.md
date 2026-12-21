# Runbook

| Symptom | Check | Action |
| --- | --- | --- |
| `lab` fails to start | `lab logs` | If port 8080 is taken, set `LAB_PORT=8081` |
| Checks bypass limits (`X-RateLimit-Bypass`) | `lab status` | Valkey is unreachable: `heal`, or `lab start valkey` |
| 503 on rule creation | `lab status` | Database is unreachable: `heal`, or `lab start postgres` |
| Unexpected 429s | `GET /api/rules` | Inspect rule capacity/refill or client key extraction (`X-Real-Ip`) |
| One instance down | `lab logs api-1` | `lab start api-1`; Traefik routes to `api-2` meanwhile |
