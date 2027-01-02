package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	eventsChannel = "chat:events"
	presenceTTL   = 30 * time.Second
	cacheTimeout  = 150 * time.Millisecond
)

type busEvent struct {
	Type     string     `json:"type"`
	Members  []string   `json:"members,omitempty"`
	Message  *Message   `json:"message,omitempty"`
	Ack      *AckResult `json:"ack,omitempty"`
	User     string     `json:"user,omitempty"`
	Online   *bool      `json:"online,omitempty"`
	Instance string     `json:"instance,omitempty"`
}

type bus struct {
	rdb            *redis.Client
	hub            *hub
	instance       string
	pubsubReceived atomic.Int64
}

func newBus(rdb *redis.Client, h *hub, instance string) *bus {
	return &bus{rdb: rdb, hub: h, instance: instance}
}

func (b *bus) ping(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	return b.rdb.Ping(c).Err()
}

func (b *bus) setPresence(ctx context.Context, user string) {
	c, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	_ = b.rdb.Set(c, "presence:"+user, b.instance, presenceTTL).Err()
}

func (b *bus) clearPresence(ctx context.Context, user string) {
	c, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	_ = b.rdb.Del(c, "presence:"+user).Err()
}

func (b *bus) getPresence(ctx context.Context, user string) (bool, string, error) {
	c, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	val, err := b.rdb.Get(c, "presence:"+user).Result()
	if errors.Is(err, redis.Nil) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, val, nil
}

// publish sends an event to Valkey Pub/Sub. It returns true if Valkey accepted it.
func (b *bus) publish(ctx context.Context, ev busEvent) bool {
	data, err := json.Marshal(ev)
	if err != nil {
		return false
	}
	c, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := b.rdb.Publish(c, eventsChannel, data).Err(); err != nil {
		return false
	}
	return true
}

// subscribeLoop listens on Valkey Pub/Sub and delivers matching events to local WebSockets.
func (b *bus) subscribeLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		sub := b.rdb.Subscribe(ctx, eventsChannel)
		ch := sub.Channel()
		for {
			select {
			case <-ctx.Done():
				_ = sub.Close()
				return
			case msg, ok := <-ch:
				if !ok {
					goto reconnect
				}
				b.pubsubReceived.Add(1)
				var ev busEvent
				if err := json.Unmarshal([]byte(msg.Payload), &ev); err != nil {
					continue
				}
				if len(ev.Members) > 0 {
					b.hub.deliver(ev.Members, []byte(msg.Payload))
				}
			}
		}
	reconnect:
		_ = sub.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
			log.Printf("[%s] reconnecting Valkey Pub/Sub subscriber", b.instance)
		}
	}
}

// presenceRefreshLoop keeps presence keys alive for locally connected users.
func (b *bus) presenceRefreshLoop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, u := range b.hub.activeUsers() {
				b.setPresence(ctx, u)
			}
		}
	}
}
