// Package chat describes system 04: its manifest, schema, load profile and scenarios.
package chat

import (
	_ "embed"

	"sdlab/platform/lib"
)

// Schema creates the tables and seeds the default conversation. It is safe to run more than once.
//
//go:embed db/001_init.sql
var Schema string

// Manifest drives the CLI and the web page.
var Manifest = lib.Manifest{
	ID:      "04-chat",
	Name:    "Chat",
	Summary: "Real-time 1:1 and group messaging: RFC 6455 WebSockets, Valkey Pub/Sub routing, per-conversation sequence numbers in PostgreSQL, and ephemeral presence.",
	Architecture: []string{
		"                      [client]   browser, CLI, load test",
		"                          │",
		"                          ▼",
		"                    ┌───────────┐          ┌─────────┐",
		"                    │ [gateway] │─────────▶│  [web]  │   nginx, static files",
		"                    └─────┬─────┘          └─────────┘",
		"                          │   Traefik: HTTP + WebSocket",
		"              ┌───────────┴───────────┐",
		"              ▼                       ▼",
		"        ┌───────────┐           ┌───────────┐",
		"        │ [chat-1]  │           │ [chat-2]  │   Go, stateless",
		"        └─────┬─────┘           └─────┬─────┘",
		"              └───────────┬───────────┘",
		"    ══════════════════[control]══════════════════   fault proxy",
		"              ┌───────────┴───────────┐",
		"              ▼                       ▼",
		"       ┌─────────────┐         ┌──────────────┐",
		"       │   [cache]   │         │  [database]  │",
		"       │   Valkey    │         │  PostgreSQL  │",
		"       │PubSub + pres│         │msgs + seqs   │",
		"       └─────────────┘         └──────────────┘",
	},
	Services: []lib.Service{
		{ID: "gateway", Tech: "Traefik", Role: "Routes HTTP and upgrades WebSockets across chat-1 and chat-2", OnFailure: "The site and WebSockets are unreachable: it is the only entry point."},
		{ID: "web", Tech: "nginx", Role: "Serves the two-pane chat web page", OnFailure: "The page does not load. The chat API and WebSockets keep working."},
		{ID: "chat-1", Tech: "Go", Role: "Holds WebSocket connections, persists messages, fans out via Valkey", OnFailure: "Clients reconnect through Traefik to chat-2 and catch up via after_seq."},
		{ID: "chat-2", Tech: "Go", Role: "Holds WebSocket connections, persists messages, fans out via Valkey", OnFailure: "Clients reconnect through Traefik to chat-1 and catch up via after_seq."},
		{ID: "cache", Tech: "Valkey", Role: "Pub/Sub bus (chat:events) and ephemeral presence keys (30s TTL)", OnFailure: "Cross-instance push and presence pause; durable PostgreSQL writes and history continue."},
		{ID: "database", Tech: "PostgreSQL", Role: "Source of truth for conversations, members, per-conversation seq, and messages", OnFailure: "Durable writes and history reads return 503 instead of dropping messages."},
		{ID: "control", Tech: "Go", Role: "Fault proxy, scenarios and load generator", OnFailure: "Chat instances lose Valkey and PostgreSQL because traffic passes through it."},
	},
	Flows: lib.Flows{
		{Name: "send", Steps: []string{
			"client   -> gateway    POST /api/messages (or WS send) {conversationId, sender, body, clientMsgId}",
			"gateway  -> chat       picks chat-1 or chat-2",
			"chat     -> database   tx: check membership, deduplicate clientMsgId, increment last_seq, insert message",
			"chat     -> cache      PUBLISH chat:events {type: message, members, message} (150 ms timeout)",
			"cache    -> chat-1,2   both instances receive event and push to matching local WebSockets",
			"chat     -> client     201 Created (or 200 OK on duplicate clientMsgId)",
		}},
		{Name: "catchup", Steps: []string{
			"client   -> gateway    GET /api/conversations/{id}/messages?user=...&after_seq=N",
			"gateway  -> chat       picks chat-1 or chat-2",
			"chat     -> database   verify membership, SELECT ... WHERE seq > N ORDER BY seq ASC",
			"chat     -> client     200 OK with ordered missed messages",
		}},
		{Name: "ack", Steps: []string{
			"client   -> gateway    POST /api/conversations/{id}/ack {user, seq, kind}",
			"chat     -> database   UPDATE conversation_members SET last_read_seq = GREATEST(...)",
			"chat     -> cache      PUBLISH chat:events {type: ack, members, ack}",
			"chat     -> client     200 OK with updated watermarks",
		}},
	},
	Decisions: [][2]string{
		{"WebSocket + HTTP", "Real-time push over pure-stdlib RFC 6455 WebSockets; durable history and catch-up over REST."},
		{"Valkey Pub/Sub", "Chat instances stay stateless for routing and never need an instance-to-instance RPC mesh."},
		{"Per-conversation seq", "Atomic last_seq increment in PostgreSQL gives gap-free total order without global contention."},
		{"Idempotent writes", "Unique (conversation_id, sender_id, client_msg_id) turns client retries into safe 200 replays."},
		{"Ephemeral presence", "Presence lives in Valkey with a 30s TTL so connect/disconnect storms never hit PostgreSQL."},
	},
	Metrics: []lib.Metric{
		{Key: "connections", Label: "active WebSockets (this instance)"},
		{Key: "messagesSent", Label: "messages persisted (this instance)"},
		{Key: "pubsubReceived", Label: "Pub/Sub events received (this instance)"},
	},
}
