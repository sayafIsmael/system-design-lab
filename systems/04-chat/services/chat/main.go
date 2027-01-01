package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"sdlab/platform/lib"
	chat "sdlab/systems/04-chat"
)

var validUserRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

func validUser(u string) bool {
	return validUserRe.MatchString(u)
}

type server struct {
	instance     string
	store        *store
	bus          *bus
	hub          *hub
	messagesSent atomic.Int64
}

func main() {
	instance := lib.Str("INSTANCE", "chat-1")
	port := lib.Int("PORT", 3000)
	dbURL := lib.Str("DATABASE_URL", "postgres://lab:lab-local-only@control:5440/lab")
	valkeyURL := lib.Str("VALKEY_URL", "redis://control:6390")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("[%s] pgxpool: %v", instance, err)
	}
	defer pool.Close()

	// Wait for PostgreSQL and apply schema idempotently.
	for i := range 30 {
		c, cCancel := context.WithTimeout(ctx, 2*time.Second)
		_, err = pool.Exec(c, chat.Schema)
		cCancel()
		if err == nil {
			break
		}
		if i == 29 {
			log.Fatalf("[%s] schema init failed: %v", instance, err)
		}
		time.Sleep(500 * time.Millisecond)
	}

	opts, err := redis.ParseURL(valkeyURL)
	if err != nil {
		log.Fatalf("[%s] valkey url: %v", instance, err)
	}
	rdb := redis.NewClient(opts)
	defer rdb.Close()

	h := newHub()
	b := newBus(rdb, h, instance)
	s := &server{
		instance: instance,
		store:    &store{pool: pool},
		bus:      b,
		hub:      h,
	}

	go b.subscribeLoop(ctx)
	go b.presenceRefreshLoop(ctx)

	lib.Serve(port, instance, s.handle)
}

func (s *server) handle(w http.ResponseWriter, r *http.Request) error {
	path := r.URL.Path
	switch {
	case path == "/api/health" && r.Method == "GET":
		return s.handleHealth(w, r)
	case path == "/api/conversations" && r.Method == "GET":
		return s.handleListConversations(w, r)
	case path == "/api/conversations" && r.Method == "POST":
		return s.handleCreateConversation(w, r)
	case path == "/api/messages" && r.Method == "POST":
		return s.handleSendMessage(w, r)
	case strings.HasPrefix(path, "/api/conversations/") && strings.HasSuffix(path, "/messages") && r.Method == "GET":
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/conversations/"), "/messages")
		return s.handleListMessages(w, r, id)
	case strings.HasPrefix(path, "/api/conversations/") && strings.HasSuffix(path, "/ack") && r.Method == "POST":
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/conversations/"), "/ack")
		return s.handleAck(w, r, id)
	case strings.HasPrefix(path, "/api/presence/") && r.Method == "GET":
		user := strings.TrimPrefix(path, "/api/presence/")
		return s.handlePresence(w, r, user)
	case path == "/ws" && r.Method == "GET":
		return s.handleWS(w, r)
	default:
		return lib.Fail(404, "Not found")
	}
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) error {
	dbStatus := "up"
	if err := s.store.ping(r.Context()); err != nil {
		dbStatus = "down"
	}
	cacheStatus := "up"
	if err := s.bus.ping(r.Context()); err != nil {
		cacheStatus = "down"
	}
	status := "ok"
	code := 200
	if dbStatus == "down" {
		status = "degraded"
		code = 503
	} else if cacheStatus == "down" {
		status = "degraded"
	}

	lib.JSON(w, code, map[string]any{
		"status":         status,
		"instance":       s.instance,
		"database":       dbStatus,
		"cache":          cacheStatus,
		"connections":    s.hub.connections(),
		"messagesSent":   s.messagesSent.Load(),
		"pubsubReceived": s.bus.pubsubReceived.Load(),
	})
	return nil
}

func (s *server) handleListConversations(w http.ResponseWriter, r *http.Request) error {
	user := strings.TrimSpace(r.URL.Query().Get("user"))
	if !validUser(user) {
		return lib.Fail(400, "Invalid or missing user query parameter")
	}
	convs, err := s.store.listConversations(r.Context(), user)
	if err != nil {
		return err
	}
	lib.JSON(w, 200, map[string]any{"conversations": convs})
	return nil
}

func (s *server) handleCreateConversation(w http.ResponseWriter, r *http.Request) error {
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	name, _ := body["name"].(string)
	name = strings.TrimSpace(name)
	if len(name) > 100 {
		return lib.Fail(400, "Group name must be at most 100 characters")
	}

	rawMembers, ok := body["members"].([]any)
	if !ok || len(rawMembers) < 2 || len(rawMembers) > 50 {
		return lib.Fail(400, "members must be an array of 2 to 50 user IDs")
	}
	seen := make(map[string]struct{}, len(rawMembers))
	members := make([]string, 0, len(rawMembers))
	for _, rm := range rawMembers {
		m, ok := rm.(string)
		m = strings.TrimSpace(m)
		if !ok || !validUser(m) {
			return lib.Fail(400, "Every member must be a valid user ID")
		}
		if _, dup := seen[m]; dup {
			return lib.Fail(400, "Duplicate member in members list")
		}
		seen[m] = struct{}{}
		members = append(members, m)
	}

	conv, created, err := s.store.createConversation(r.Context(), name, members)
	if err != nil {
		return err
	}
	status := 200
	if created {
		status = 201
	}
	lib.JSON(w, status, conv)
	return nil
}

func (s *server) handleSendMessage(w http.ResponseWriter, r *http.Request) error {
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	convID, _ := body["conversationId"].(string)
	sender, _ := body["sender"].(string)
	text, _ := body["body"].(string)
	clientMsgID, _ := body["clientMsgId"].(string)

	convID = strings.TrimSpace(convID)
	sender = strings.TrimSpace(sender)
	clientMsgID = strings.TrimSpace(clientMsgID)

	if convID == "" || !validUser(sender) {
		return lib.Fail(400, "conversationId and valid sender are required")
	}
	if len(text) == 0 || len(text) > 4000 {
		return lib.Fail(400, "body must be between 1 and 4000 characters")
	}
	if len(clientMsgID) > 128 {
		return lib.Fail(400, "clientMsgId must be at most 128 characters")
	}

	msg, created, err := s.persistAndFanout(r.Context(), convID, sender, text, clientMsgID)
	if err != nil {
		return err
	}
	status := 200
	if created {
		status = 201
	}
	lib.JSON(w, status, msg)
	return nil
}

func (s *server) persistAndFanout(ctx context.Context, convID, sender, text, clientMsgID string) (Message, bool, error) {
	msg, members, created, err := s.store.sendMessage(ctx, convID, sender, text, clientMsgID)
	if err != nil {
		return Message{}, false, err
	}
	if created {
		s.messagesSent.Add(1)
		ev := busEvent{
			Type:     "message",
			Members:  members,
			Message:  &msg,
			Instance: s.instance,
		}
		if !s.bus.publish(ctx, ev) {
			// Valkey is down; deliver to local WebSockets directly.
			if data, err := json.Marshal(ev); err == nil {
				s.hub.deliver(members, data)
			}
		}
	}
	return msg, created, nil
}

func (s *server) handleListMessages(w http.ResponseWriter, r *http.Request, convID string) error {
	if convID == "" || strings.Contains(convID, "/") {
		return lib.Fail(400, "Invalid conversation ID")
	}
	user := strings.TrimSpace(r.URL.Query().Get("user"))
	if !validUser(user) {
		return lib.Fail(400, "Invalid or missing user query parameter")
	}
	var afterSeq int64
	if raw := r.URL.Query().Get("after_seq"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return lib.Fail(400, "after_seq must be a non-negative integer")
		}
		afterSeq = v
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			return lib.Fail(400, "limit must be between 1 and 200")
		}
		limit = v
	}
	msgs, err := s.store.listMessages(r.Context(), convID, user, afterSeq, limit)
	if err != nil {
		return err
	}
	lib.JSON(w, 200, map[string]any{
		"conversationId": convID,
		"messages":       msgs,
	})
	return nil
}

func (s *server) handleAck(w http.ResponseWriter, r *http.Request, convID string) error {
	if convID == "" || strings.Contains(convID, "/") {
		return lib.Fail(400, "Invalid conversation ID")
	}
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	user, _ := body["user"].(string)
	user = strings.TrimSpace(user)
	if !validUser(user) {
		return lib.Fail(400, "Valid user is required")
	}
	seqFloat, ok := body["seq"].(float64)
	seq := int64(seqFloat)
	if !ok || seq < 1 {
		return lib.Fail(400, "seq must be a positive integer")
	}
	kind, _ := body["kind"].(string)
	if kind == "" {
		kind = "read"
	}
	if kind != "delivered" && kind != "read" {
		return lib.Fail(400, "kind must be delivered or read")
	}

	res, members, err := s.store.ackConversation(r.Context(), convID, user, seq, kind)
	if err != nil {
		return err
	}
	ev := busEvent{
		Type:     "ack",
		Members:  members,
		Ack:      &res,
		Instance: s.instance,
	}
	if !s.bus.publish(r.Context(), ev) {
		if data, err := json.Marshal(ev); err == nil {
			s.hub.deliver(members, data)
		}
	}
	lib.JSON(w, 200, res)
	return nil
}

func (s *server) handlePresence(w http.ResponseWriter, r *http.Request, user string) error {
	user = strings.TrimSpace(user)
	if !validUser(user) || strings.Contains(user, "/") {
		return lib.Fail(400, "Invalid user")
	}
	online, inst, err := s.bus.getPresence(r.Context(), user)
	if err != nil {
		return lib.Fail(503, "Presence store unavailable")
	}
	resp := map[string]any{
		"user":   user,
		"online": online,
	}
	if online {
		resp["instance"] = inst
	}
	lib.JSON(w, 200, resp)
	return nil
}

func (s *server) handleWS(w http.ResponseWriter, r *http.Request) error {
	user := strings.TrimSpace(r.URL.Query().Get("user"))
	if !validUser(user) {
		return lib.Fail(400, "Invalid or missing user query parameter")
	}
	conn, reader, err := upgradeWS(w, r)
	if err != nil {
		return lib.Fail(400, err.Error())
	}

	ws := newWSConn(user, conn, reader)
	s.hub.add(ws)
	s.bus.setPresence(context.Background(), user)

	// Send initial welcome frame with the instance name.
	if hello, err := json.Marshal(map[string]any{
		"type":     "connected",
		"user":     user,
		"instance": s.instance,
	}); err == nil {
		ws.enqueue(encodeWSFrame(0x1, hello))
	}

	go writeWSLoop(ws)
	s.readWSLoop(ws)

	if s.hub.remove(ws) {
		s.bus.clearPresence(context.Background(), user)
	}
	ws.close()
	return nil
}

func (s *server) readWSLoop(ws *wsConn) {
	for {
		opcode, payload, err := readWSFrame(ws.reader)
		if err != nil {
			return
		}
		switch opcode {
		case 0x8: // Close
			ws.enqueue(encodeWSFrame(0x8, nil))
			return
		case 0x9: // Ping
			ws.enqueue(encodeWSFrame(0xA, payload))
		case 0xA: // Pong
			continue
		case 0x1: // Text
			s.handleWSCommand(ws, payload)
		}
	}
}

func (s *server) handleWSCommand(ws *wsConn, payload []byte) {
	var cmd struct {
		Type           string `json:"type"`
		ConversationID string `json:"conversationId"`
		Body           string `json:"body"`
		ClientMsgID    string `json:"clientMsgId"`
		Seq            int64  `json:"seq"`
		Kind           string `json:"kind"`
	}
	if err := json.Unmarshal(payload, &cmd); err != nil {
		s.sendWSError(ws, "Invalid JSON frame")
		return
	}
	switch cmd.Type {
	case "ping":
		if data, err := json.Marshal(map[string]string{"type": "pong"}); err == nil {
			ws.enqueue(encodeWSFrame(0x1, data))
		}
	case "send":
		if cmd.ConversationID == "" || len(cmd.Body) == 0 || len(cmd.Body) > 4000 {
			s.sendWSError(ws, "conversationId and body (1..4000 chars) are required")
			return
		}
		if _, _, err := s.persistAndFanout(context.Background(), cmd.ConversationID, ws.user, cmd.Body, cmd.ClientMsgID); err != nil {
			s.sendWSError(ws, err.Error())
		}
	case "ack":
		if cmd.ConversationID == "" || cmd.Seq < 1 {
			s.sendWSError(ws, "conversationId and positive seq are required")
			return
		}
		kind := cmd.Kind
		if kind == "" {
			kind = "read"
		}
		res, members, err := s.store.ackConversation(context.Background(), cmd.ConversationID, ws.user, cmd.Seq, kind)
		if err != nil {
			s.sendWSError(ws, err.Error())
			return
		}
		ev := busEvent{Type: "ack", Members: members, Ack: &res, Instance: s.instance}
		if !s.bus.publish(context.Background(), ev) {
			if data, err := json.Marshal(ev); err == nil {
				s.hub.deliver(members, data)
			}
		}
	default:
		s.sendWSError(ws, "Unknown frame type")
	}
}

func (s *server) sendWSError(ws *wsConn, msg string) {
	if data, err := json.Marshal(map[string]string{"type": "error", "error": msg}); err == nil {
		ws.enqueue(encodeWSFrame(0x1, data))
	}
}
