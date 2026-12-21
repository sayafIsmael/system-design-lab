# Capacity estimates

These are assumptions for a design exercise, not measurements.

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Request rate | 10,000 req/s average | plan 30,000 req/s peak |
| Active keys | 1,000,000 distinct IP / API keys in window | 1M keys |
| Counter memory | 1M keys × ~100 bytes (key + tokens + timestamp + overhead) | about 100 MB in Valkey |
| Rule storage | 10,000 rules × 500 bytes | about 5 MB in PostgreSQL |
| Network per check | ~200 bytes Valkey command + reply | ~6 MB/s at 30,000 req/s |

Counters are small and ephemeral (bounded by TTL), so memory stays flat; rule reads are cached in-process and refreshed asynchronously.
