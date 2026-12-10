// Moves click events from the stream into PostgreSQL, at least once.
package main

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"sdlab/platform/lib"
	"sdlab/systems/01-url-shortener/services/shortener"
)

const group = "analytics"

var consumer = lib.Str("INSTANCE", "worker-1")

// read returns entries: "0" for delivered but unacknowledged ones, ">" for new ones.
func read(ctx context.Context, cache *redis.Client, from string) ([]redis.XMessage, error) {
	streams, err := cache.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group: group, Consumer: consumer, Count: 500, Block: time.Second,
		Streams: []string{shortener.ClickStream, from},
	}).Result()
	if errors.Is(err, redis.Nil) || (err == nil && len(streams) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return streams[0].Messages, nil
}

func save(ctx context.Context, store *shortener.Store, cache *redis.Client, entries []redis.XMessage) error {
	var ids, codes []string
	var times []time.Time
	var done []string
	for _, e := range entries {
		done = append(done, e.ID)
		code, ok := e.Values["code"].(string)
		millis, err := strconv.ParseInt(strings.Split(e.ID, "-")[0], 10, 64)
		if !ok || err != nil {
			continue // Nothing to save, for example an entry already trimmed from the stream.
		}
		ids = append(ids, e.ID)
		codes = append(codes, code)
		times = append(times, time.UnixMilli(millis))
	}
	if err := store.SaveClicks(ctx, ids, codes, times); err != nil {
		return err
	}
	// Acknowledge only after the write succeeded.
	return cache.XAck(ctx, shortener.ClickStream, group, done...).Err()
}

func consume(ctx context.Context, store *shortener.Store, cache *redis.Client) error {
	err := cache.XGroupCreateMkStream(ctx, shortener.ClickStream, group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}
	// First retry anything delivered earlier but never acknowledged.
	batch, err := read(ctx, cache, "0")
	if err != nil {
		return err
	}
	if len(batch) == 0 {
		if batch, err = read(ctx, cache, ">"); err != nil || len(batch) == 0 {
			return err
		}
	}
	return save(ctx, store, cache, batch)
}

func main() {
	store, err := shortener.NewStore()
	if err != nil {
		log.Fatalf("[%s] %v", consumer, err)
	}
	cache, err := shortener.NewCache(true)
	if err != nil {
		log.Fatalf("[%s] %v", consumer, err)
	}
	log.Printf("[%s] consuming %q", consumer, shortener.ClickStream)
	for {
		if err := consume(context.Background(), store, cache); err != nil {
			time.Sleep(500 * time.Millisecond)
		}
	}
}
