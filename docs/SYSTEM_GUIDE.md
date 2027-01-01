# System guide

The contract every system follows, so that a reviewer who has read one can read all ten.

## Language and edge

- Every backend is written in **Go**, for all current and future systems: services, workers, the
  control service, tools and tests ([ADR 0005](../systems/01-url-shortener/docs/adr/0005-go-backend.md)).
  The web front end is plain JavaScript.
  The structure check fails on backend code in another language, and on JavaScript outside a system's `web/`.
- Every system's edge and load balancer is **Traefik**
  ([ADR 0006](../systems/01-url-shortener/docs/adr/0006-traefik-edge.md)). nginx is used only where
  Traefik cannot do the job or does it clearly worse, such as serving static files.
- Using something else needs the owner's explicit decision, recorded in an ADR.
- A custom Traefik `serversTransport` must set `maxIdleConnsPerHost`, or it reconnects constantly.

## Layout

```text
systems/NN-name/
├── README.md          the story: problem, design, results, limits
├── compose.yaml       everything this system needs, started with one command
├── system.go          name, ASCII architecture, flows, decisions (drives CLI and web)
├── scenarios.go       executable checks (drives CLI, web and tests)
├── services/          source code
├── db/                schema
├── gateway/           edge configuration
├── web/               front end for this system
├── api/openapi.yaml   contract, written before the code
├── docs/              requirements.md, capacity.md, runbook.md, adr/
├── requests/          ready-to-send HTTP requests
└── tests/             unit and integration tests
```

## Order of work

| Step | Output | Done when |
| --- | --- | --- |
| 1. Frame | requirements.md | Scope, targets and exclusions are written |
| 2. Estimate | capacity.md | Traffic and storage arithmetic is shown |
| 3. Contract | openapi.yaml | Every endpoint and error is listed |
| 4. Decide | docs/adr/ | Each real choice has options and a cost |
| 5. Walking skeleton | compose.yaml, one endpoint | `lab up` is green |
| 6. Features | services/ | Unit tests pass |
| 7. Scenarios | scenarios.go | All four groups are covered and pass |
| 8. Front end | web/ | A stranger can try the system without reading code |
| 9. Measure | README results | Numbers recorded with machine specs |
| 10. Publish | catalog.json status `built` | The structure check, `lab test` and `lab run all` pass |

## Scenario groups

Every system covers `happy path`, `bad input`, `scale` and `failure`.
A failure scenario injects the fault, checks behaviour during it, removes it and checks recovery.

## Adding a system

1. `docker run --rm -v "${PWD}:/src" -w /src golang:1.27-alpine go run ./platform/tools/newsystem 03-notification-service`
2. Write steps 1 to 4 before any code.
3. Copy `compose.yaml`, `system.go`, `scenarios.go`, `gateway/` and `web/` from the newest built system and adapt them.
   Set `SYSTEM: NN-name` as a build argument in the compose file.
4. Register the system in `platform/control/server.go`: its `Manifest`, its `Scenarios` and its `Load` profile.
5. Terminal commands that only make sense for this system go in `platform/cli/<name>.go`, registered in `systemCommands`.
6. Set its status in `systems/catalog.json` to `built` only when it passes the structure check.

What the platform gives every system, so nothing in it is written twice:

- **One Dockerfile.** `SYSTEM` selects the folder. Every `main` package under `systems/NN-name/services/` becomes a program named after its folder.
- **Launchers.** `LAB_SYSTEM=NN` selects the system; without it `lab` runs system 01. One system runs at a time, because they share port 8080. Each system keeps its own data volume.
- **Control service.** Faults (`cache`, `database`), scenarios and load, driven by the system's `Manifest.Metrics`, `Scenarios` and `Load`. `Manifest.Metrics` names the `/api/health` fields the terminal shows under `status`.
- **Integration tests skip themselves** when the running stack is another system (`lib.ActiveSystem`), so `go test ./...` is safe whichever system is up.

A system's `README.md` has a table of claims, and its tests check that every scenario it lists exists (see system 02's `TestReadmeAndScenariosAgree`).

## Quality bar

- Services are stateless where possible and report health.
- Every dependency call has a timeout and a stated behaviour when it fails.
- Writes that can be repeated are idempotent.
- Input is validated at the edge of the service.
- The same instructions work on Windows, macOS and Linux with only Docker installed.
