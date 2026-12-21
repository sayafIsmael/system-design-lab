# Capacity estimates

Planning figures are assumptions for a design exercise. Rows marked **measured** come from this repository's lab on one machine (see the README for the machine) and are one run each.

## Traffic

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Average rate | assumption | 10,000 checks/s |
| Peak rate | 3 × average | 30,000 checks/s |
| Checks per day | 10,000 × 86,400 | 864 million |

## Valkey (counters)

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Active buckets | assumption: 1,000,000 distinct IPs or API keys inside one bucket lifetime | 1M keys |
| Memory per bucket | **measured**: 200,000 keys of the real shape (`rl:rule_default:10.x.y.z`, 2 hash fields, a TTL) grew Valkey by 122 bytes each | 122 B |
| Counter memory | 1M × 122 B | about 122 MB |
| Memory limit in the lab | 122 MB plus headroom, so the lab sets `maxmemory` to 256 MB. At 128 MB there is no headroom, and an evicted bucket is a full bucket, so eviction would quietly let a client through | 256 MB |
| Bucket lifetime | `ceil(capacity / refill) + 1` seconds: a bucket expires only once it would be full again, so nothing is lost | 3 s for 10 at 5/s; 1,001 s for 1,000 at 1/s |
| Script throughput | **measured**: `valkey-benchmark`, the real script through `EVALSHA`, 50 clients, one key, inside the Valkey container | about 50,000 per second |
| Valkey operations at peak | one script call per check | 30,000/s: inside one node's measured ceiling, but with little room. Past this, shard by key (see "At 100 times the load" in the README) |
| Network per check | about 200 B command and reply | about 6 MB/s at 30,000/s |

A hot key is limited by one node's single thread, not by memory: 50,000/s is the most any one bucket can be checked.

## PostgreSQL and the API instances

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Rule storage | 10,000 rules × 500 B | about 5 MB |
| Rules read by an idle instance | one `count(*)` and `max(updated_at)` query a second per instance | 2 queries/s for 2 instances, however many rules exist |
| Rules read on a change | all rules, once per instance, 5 MB at the extreme | rare |
| Check path database reads | the rules are in memory | 0 |
| API instances | **measured**: two instances sustained 8,402 checks/s on a 6-CPU Docker VM while the load generator and Traefik shared it | about 4,200 per instance, bound by the shared CPUs, not by Valkey |
| Instances for 30,000/s | 30,000 ÷ 4,200, rounded up, plus one spare | 9, behind a load balancer. The limiter adds nothing to scale except Valkey |

The checks are small and the buckets disappear on their own, so memory stays flat. Rules are small and read rarely, so the database never matters for speed.
