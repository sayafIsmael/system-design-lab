# Roadmap

| # | System | Status |
| --- | --- | --- |
| 1 | URL shortener | MVP built |
| 2 | Rate limiter and API gateway | MVP built |
| 3 | Notification service | design written, code next |
| 4 | Chat | planned |
| 5 | News feed | planned |
| 6 | Video platform | planned |
| 7 | File sync | planned |
| 8 | Ride hailing | planned |
| 9 | Ticket booking | planned |
| 10 | Payments and wallet | planned |

## Still open for system 01

- [x] First run on a real Docker engine, with measured results
- [x] Backend ported to Go, gateway moved to Traefik
- [x] Remove the unused TypeScript files and npm setup
- [ ] Prometheus and Grafana as an optional profile
- [ ] Manim animation of cache-aside and base62 encoding
- [ ] Choose a licence before publishing

## Still open for system 02

- [ ] Local in-memory fallback limiter for fail-open routes while Valkey is away (ADR 0003, option 3)
- [ ] A fault for the upstream service, so that 502 and 504 get a scenario
- [ ] Measure on a second machine, with the load generator outside the Docker VM
- [ ] Prometheus and Grafana as an optional profile (shared with system 01)
