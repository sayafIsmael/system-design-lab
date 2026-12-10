# 0006. Traefik at the edge, nginx only for static files

## Context
The owner chose Traefik as the reverse proxy for every system.

## Options
nginx for everything; Traefik plus nginx for page files; Traefik with page files served by a Go service.

## Decision
Traefik routes and balances, configured from files, with no dashboard and no access to the Docker
socket. Traefik cannot serve static files, so a small nginx service (`web`) does that behind it.

## Measurement
Same Go APIs, 50 users, 20 seconds per run, on an i5-10400 with Docker limited to 6 CPUs.

| Edge | Requests per second | Worst p95 | Proxy CPU |
| --- | --- | --- | --- |
| nginx | 6,900 to 7,500 | 19 to 44 ms | about 80% |
| Traefik, custom transport without an idle connection limit | 1,900 to 3,500 | 91 to 95 ms | 200 to 355% |
| Traefik with `maxIdleConnsPerHost: 200` | 7,700 to 7,900 | 18 to 22 ms | about 160% |

nginx and the corrected Traefik were measured in separate sets of runs.

## Cost of this decision
Traefik used about twice the CPU of nginx for similar throughput, and one more container serves the
page files.
