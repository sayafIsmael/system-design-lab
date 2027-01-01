# 0001. TypeScript on Node, no web framework, no front-end build

The language choice is superseded by [0005](0005-go-backend.md): every backend is Go.

## Context
The MVP must build quickly, stay small and be easy to read.

## Options
Go services; TypeScript with a framework and a React build; TypeScript with the standard library and plain web modules.

## Decision
TypeScript run directly by Node, the built-in HTTP server, two runtime libraries (`pg`, `ioredis`) and a no-build front end.

## Cost of this decision
Routing and validation are written by hand, and Go would give higher throughput per core. Revisit when a system needs it.
