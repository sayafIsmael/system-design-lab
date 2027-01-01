# 03. Notification service

> Send email, SMS and push messages for other services. The hard part: never lose an accepted message, and avoid sending it twice, while providers are slow, failing or down.

**Status: design only.** There is no code to run yet, so nothing here is measured.

## Simplest design, and where it breaks

The API calls the provider while the caller waits. A slow provider makes every caller slow, a failed call loses the message, and a caller that retries sends it twice.

## Proposed design

```mermaid
flowchart LR
  C([Calling service]) --> G["gateway<br/>Traefik"] --> A["api x2<br/>Go"]
  A -->|"one commit: accept and queue"| P[("PostgreSQL<br/>notifications, attempts, preferences")]
  W["worker x2<br/>Go"] -->|"claim due rows"| P
  W -->|"send, with the notification id"| F["provider<br/>Go, simulated email, SMS, push"]
```

## Design documents

[Requirements](docs/requirements.md) · [Capacity](docs/capacity.md) · [API](api/openapi.yaml) · [Queue in PostgreSQL](docs/adr/0001-queue-in-postgresql.md) · [Delivery guarantee](docs/adr/0002-at-least-once.md) · [Retries and isolation](docs/adr/0003-retries-and-isolation.md)
