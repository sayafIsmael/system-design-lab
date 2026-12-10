# 0004. Valkey streams for clicks, limiter fails open

## Options
Write the click during the redirect; Kafka; a Valkey stream with a consumer group.

## Decision
A stream: one less system to run. The worker acknowledges only after the insert, and the stream id is the primary key, so redelivery is harmless. If Valkey is unreachable, rate limiting is skipped.

## Cost of this decision
Clicks are lost during a cache outage, and the stream is capped at about 100,000 entries. Valkey keeps no data on disk here.
