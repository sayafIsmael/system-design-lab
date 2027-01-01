# Capacity estimates

Every input is an assumption for planning. Nothing here is measured.

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Average rate | 10,000,000 per day / 86,400 s | about 116 per second |
| Peak rate | 10 x average | about 1,160 per second |
| Sends in flight at peak | 1,160 per second x 0.2 s provider latency | about 232 |
| Storage per day | 10,000,000 x 1.3 KB (row, attempt, indexes) | about 13 GB |
| Storage kept | 13 GB x 30 days | about 390 GB |
| Backlog after a 10 minute provider outage at peak | 1,160 x 600 s | about 696,000 rows, 0.9 GB |
| Database writes at peak | 1,160 x 3 (insert, claim, result and attempt in one commit) | about 3,500 commits per second |

## What this means

- Two workers with 128 concurrent sends each cover 232 in flight with little to spare; the limit is configurable.
- Draining a backlog needs capacity above the incoming rate: at twice the peak, 10 minutes of backlog clears in about 10 minutes.
- The commit rate is the figure most likely to be wrong for the queue in PostgreSQL (ADR 0001). Measure it before claiming any throughput.
- At this size, 30 days of history needs partitioning by day so old data can be dropped cheaply. Not in the MVP.
