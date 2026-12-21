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

Each system has its own stack. System 01 runs by default. To run another, set `LAB_SYSTEM` to its number first (`set LAB_SYSTEM=02` on Windows, `LAB_SYSTEM=02 sh lab.sh` elsewhere). Only one system runs at a time, so `lab down` the current one first. The terminal commands that belong to one system (`shorten`, `check`, `burst` and so on) are listed by `help`.

## Systems

| # | System | Proves | Status |
| --- | --- | --- | --- |
| 1 | [URL shortener](systems/01-url-shortener/) | Read-heavy scale | MVP |
| 2 | [Rate limiter and API gateway](systems/02-rate-limiter/) | Protecting services | MVP |
| 3 to 10 | See the [roadmap](docs/ROADMAP.md) | | planned |

## What each system documents

```mermaid
flowchart LR
  S((One system)) --> R[Who does what]
  S --> F[How requests flow]
  S --> I[How it is set up]
  S --> U[What it uses]
  S --> X[How it fails]
  S --> T[Why this technology]
```

Start with the [URL shortener documentation](systems/01-url-shortener/docs/architecture.md). The same topics are shown live in the web page and the terminal.

## Layout

```text
platform/   shared: terminal, control service (faults, scenarios, load), Docker image
systems/    one self-contained folder per system
docs/       system guide and roadmap
```

How systems are built: [docs/SYSTEM_GUIDE.md](docs/SYSTEM_GUIDE.md).

## Developing without Docker

Go 1.27 or newer, from the repository root:

```sh
go vet ./...
go test ./...                              # unit tests; scenarios are skipped without a running stack
go run ./platform/tools/checkstructure
```
