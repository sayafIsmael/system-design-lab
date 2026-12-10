# 0005. Go for all backend code

Supersedes the language choice in [0001](0001-typescript-without-framework.md).

## Context
The owner requires Go for the backend of every system, current and future.

## Options
Stay on TypeScript; use Go for new systems only; use Go everywhere and port system 01.

## Decision
Use Go everywhere. Port system 01 and `platform/` before system 02 starts. The HTTP API, the
scenarios, the folder layout and the plain JavaScript front end stay the same.

## Cost of this decision
Working, tested code has to be rewritten and proven again by the same scenarios.

## Status
Accepted and done for system 01: all 12 scenarios and the unit tests pass. The earlier TypeScript
files are no longer used and wait for the owner to approve their removal.
