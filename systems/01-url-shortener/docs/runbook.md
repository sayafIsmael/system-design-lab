# Runbook

| Symptom | Check | Action |
| --- | --- | --- |
| `lab` fails to start | `lab logs` | If port 8080 is taken, set `LAB_PORT=8081` |
| Redirects show `BYPASS` | `lab status` | Cache is unreachable: `heal`, or `lab start valkey` |
| 503 on new links | `lab status` | Database is unreachable: `heal`, or `lab start postgres` |
| Click counts lag | stream length in `lab status` | `lab logs worker` |
| One instance down | `lab logs api-1` | `lab start api-1`; the gateway uses the other meanwhile |
| Restarted instance gets no traffic | `lab logs gateway` | Wait a few seconds for the health check, then `docker compose restart gateway` |
