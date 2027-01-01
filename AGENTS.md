# Rules for anyone (human or AI) working in this repository

Read `docs/SYSTEM_GUIDE.md` before adding or changing a system.

**Backend language: Go.** All backend code, in every current and future system, is written in Go:
APIs, workers, control services, command-line tools and their tests. Do not add backend code in
another language. The web front end stays plain JavaScript.
This applies to every kind of development here, including new features, new systems, simulated
external services, scripts that do more than launch Docker, and one-off tools. No TypeScript, Node,
Python or other runtime. Server-side code that a dependency requires in its own language, such as a
Valkey Lua script, stays short and inside a Go file.
The structure check (rule 8) enforces this: other backend languages and `package.json` fail it, and
JavaScript is allowed only under `systems/NN-name/web/`. Do not weaken the check to make it pass.

**Reverse proxy: Traefik.** Every system uses Traefik as its edge and load balancer. Use nginx only
for a job Traefik cannot do or does clearly worse, such as serving static files, and record why in an
ADR, with a measurement where speed is the reason.

Only the owner can change these two rules.

1. One system at a time. Finish it before starting the next (`docs/ROADMAP.md`).
2. Same folder layout for every system. The structure check enforces it.
3. Design first: requirements, capacity and an ADR come before code.
4. Every claim in a README has a scenario or test that proves it.
5. Never invent results. Record measured numbers with the machine they came from.
6. Add a technology only when a requirement needs it, and write down why.
7. No secrets in the repository. `.env.example` holds harmless local values only.
8. Before finishing: `docker compose run --rm --build test sh -c "go vet ./... && go run ./platform/tools/checkstructure"`,
   then `lab test`.
9. Commit messages follow Conventional Commits, for example `feat(url-shortener): add expiry`.
