# Capacity estimates

These are assumptions for a design exercise, not measurements.

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| New links | 100 million a month / 2.6 million seconds | about 40 writes/s |
| Redirects | 100 reads per write | about 4,000 reads/s, plan 12,000 peak |
| Storage | 100M × 12 × 5 years × 500 bytes | about 3 TB |
| Code space | 62^7 | about 3.5 trillion codes, far above 6 billion links |
| Hot cache | 20% of 10 million daily links × 500 bytes | about 1 GB |

Clicks dominate storage at this scale, which is why a larger design moves them out of PostgreSQL.
