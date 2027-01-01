# 0001. The queue lives in PostgreSQL

## Context
A `202` is a promise. Storing the notification and queueing it must not be able to half succeed.

## Options
1. PostgreSQL row, then publish to Valkey Streams: a crash between the two loses or orphans work, unless an outbox and a relay are added. The lab's Valkey keeps no data on disk.
2. RabbitMQ or Kafka: built for queues, but still needs the outbox, and adds a system to run.
3. The notification row is the queue. Workers claim due rows with `FOR UPDATE SKIP LOCKED`.

## Decision
Option 3. One commit both accepts and queues. Each row has `due_at`. A claim takes due rows of one channel, sets `sending`, adds one to `attempts` and moves `due_at` 30 seconds ahead (the lease). A crashed worker's rows become due again on their own. A worker records a result only if `attempts` still equals the value it claimed, so a late worker cannot overwrite a newer attempt. A partial index on `(channel, due_at)` for `queued` and `sending` rows keeps claims cheap. Idle workers poll every 200 ms.

This system therefore has no Valkey: no requirement needs it.

## Cost of this decision
The database is a single point of failure for both accepting and sending. Claims and updates create dead rows that vacuum must clear, and throughput is bounded by commit rate (see capacity). If a measurement shows that bound is too low, move to option 2 with an outbox.
