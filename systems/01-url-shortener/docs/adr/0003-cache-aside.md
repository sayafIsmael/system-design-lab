# 0003. Cache-aside with negative caching

## Decision
Read the cache first, fall back to the database, then fill the cache. Remember "not found" and "expired" for 30 seconds. The cache lifetime never exceeds the link lifetime. Cache calls time out after 150 ms.

## Cost of this decision
The first read of every link is slower, and a changed link could be stale until expiry. Links cannot be edited, so that is acceptable.
