# System guide

The contract every system follows, so that a reviewer who has read one can read all ten.

## Layout

```text
systems/NN-name/
├── README.md          the story: problem, design, results, limits
├── compose.yaml       everything this system needs, started with one command
├── system.ts          name, ASCII architecture, flows, decisions (drives CLI and web)
├── scenarios.ts       executable checks (drives CLI, web and tests)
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
| 7. Scenarios | scenarios.ts | All four groups are covered and pass |
| 8. Front end | web/ | A stranger can try the system without reading code |
| 9. Measure | README results | Numbers recorded with machine specs |
| 10. Publish | catalog.json status `built` | `npm run check` and CI pass |

## Scenario groups

Every system covers `happy path`, `bad input`, `scale` and `failure`.
A failure scenario injects the fault, checks behaviour during it, removes it and checks recovery.

## Adding a system

1. `npm run new -- 02-rate-limiter`
2. Write steps 1 to 4 before any code.
3. Copy `compose.yaml`, `system.ts` and `scenarios.ts` from system 01 and adapt them.
4. Point `compose.yaml` at the root and the launchers at the new system when it becomes the default.

Today the launchers and the CI smoke test run system 01. Making them take a system number is part of building system 02.

## Quality bar

- Services are stateless where possible and report health.
- Every dependency call has a timeout and a stated behaviour when it fails.
- Writes that can be repeated are idempotent.
- Input is validated at the edge of the service.
- The same instructions work on Windows, macOS and Linux with only Docker installed.
