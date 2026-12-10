# System Design Lab: Build It, Break It, Prove It

Ten system designs that you can run, break and inspect. Each one starts with one command and proves its claims with live scenarios. Each Project lives on it's own folder. Easy to navigate, Easy to understand.


## Quick start

You need [Docker Desktop](https://www.docker.com/products/docker-desktop/) (or Docker Engine with Compose v2). Nothing else.

| Windows | macOS and Linux |
| --- | --- |
| `.\lab` | `sh lab.sh` |

That builds and starts everything, opens <http://localhost:8080> and drops you into the `lab>` terminal.

```text
lab> arch              the architecture, coloured by live health
lab> flow redirect     a request, step by step
lab> run all           every scenario with expected and actual results
lab> load 15 20        load test with live graphs
lab> break cache       inject an outage, then `heal`
lab> help
```

The first start downloads base images, so it needs an internet connection and a few GB of free disk.

## Systems

| # | System | Proves | Status |
| --- | --- | --- | --- |
| 1 | [URL shortener](systems/01-url-shortener/) | Read-heavy scale | MVP |
| 2 to 10 | See the [roadmap](docs/ROADMAP.md) | | planned |

## Layout

```text
platform/   shared: terminal, control service (faults, scenarios, load), Docker image
systems/    one self-contained folder per system
docs/       system guide and roadmap
```

How systems are built: [docs/SYSTEM_GUIDE.md](docs/SYSTEM_GUIDE.md).

## Developing without Docker

Node 22.18 or newer: `npm ci`, then `npm run typecheck`, `npm run check` and `npm run test:unit`.
On Windows, `npm run` scripts can break when the folder path contains `&`. If they do, use `lab test`, or clone to a path without it.
