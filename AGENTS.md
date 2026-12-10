# Rules for anyone (human or AI) working in this repository

Read `docs/SYSTEM_GUIDE.md` before adding or changing a system.

1. One system at a time. Finish it before starting the next (`docs/ROADMAP.md`).
2. Same folder layout for every system. `npm run check` enforces it.
3. Design first: requirements, capacity and an ADR come before code.
4. Every claim in a README has a scenario or test that proves it.
5. Never invent results. Record measured numbers with the machine they came from.
6. Add a technology only when a requirement needs it, and write down why.
7. No secrets in the repository. `.env.example` holds harmless local values only.
8. Before finishing: `npm run typecheck && npm run check && npm run test:unit`, then `lab test`.
9. Commit messages follow Conventional Commits, for example `feat(url-shortener): add expiry`.
