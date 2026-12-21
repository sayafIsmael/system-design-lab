# 0005. Who a bucket belongs to, and guarding a service

## Context
A limit is only as good as the identity it is counted against. The limiter is also meant to sit in front of a service, not only to answer questions.

## Options for identity
1. Trust a client-supplied header for the client address: a client can pick its own bucket and never run out.
2. Use the address of the TCP connection: correct, but behind a proxy it is always the proxy.
3. Let the gateway set `X-Real-Ip` from the connection and overwrite whatever the client sent.

## Options for guarding
1. A check API only: the caller asks, then forwards the request itself.
2. A gateway mode in the API: it limits, then forwards.
3. A Traefik rate limit middleware: no code, but the counters live inside each Traefik instance, so the limit multiplies by the number of gateways and cannot use rules from the database.

## Decision
Identity: Traefik sets `X-Real-Ip` and discards a client's own value, so a client cannot choose its bucket. For `ip` rules the API uses it. For `api_key` rules the identity is the `X-Api-Key` header, which must match a safe character set; without it the request is a `400`, not an unlimited request. A `route` rule has one bucket for everybody. `POST /api/check` is the same decision for callers that forward requests themselves, and names its own key.

Guarding: `/gw/{path}` limits by the rule for `{path}`, then forwards to the `upstream` service with a connection timeout of 500 ms and a response timeout of 2 seconds (`502` or `504` when it fails). A refused request is answered by the API and never reaches the upstream. The upstream is a separate service so that a scenario can prove that.

## Cost of this decision
The API instances carry the traffic of the guarded service: a gateway mode adds a hop and puts request bodies through the limiter (capped at 16 KiB here). In a larger deployment `/api/check` called from the edge, as a Traefik forward-auth or an Envoy rate limit service, would keep bodies out of the limiter. API keys are not verified, only counted: this is a limiter, not authentication. On Docker Desktop every client reaches Traefik from the same internal address, so all `ip` buckets look like one client in the lab.
