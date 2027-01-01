// Executable scenarios for 04-chat. Each scenario creates its own users and conversations
// so runs never interfere with each other or with the playground seed data.
package chat

import (
	"bufio"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sdlab/platform/lib"
)

type object = map[string]any

func unique() string { return strconv.FormatUint(rand.Uint64N(1<<31)+1<<30, 36) }

func parallel(times int, send func(i int) lib.Reply) []lib.Reply {
	replies := make([]lib.Reply, times)
	failures := make([]any, times)
	var group sync.WaitGroup
	for i := range times {
		group.Go(func() {
			defer func() { failures[i] = recover() }()
			replies[i] = send(i)
		})
	}
	group.Wait()
	for _, f := range failures {
		if f != nil {
			panic(f)
		}
	}
	return replies
}

// wsTestClient is a minimal RFC 6455 client for scenario verification.
type wsTestClient struct {
	conn   net.Conn
	reader *bufio.Reader
}

func dialWS(user string) (*wsTestClient, error) {
	base := lib.Str("BASE_URL", "http://gateway")
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	conn, err := net.DialTimeout("tcp", host, 2*time.Second)
	if err != nil {
		return nil, err
	}
	var keyBytes [16]byte
	_, _ = crand.Read(keyBytes[:])
	key := base64.StdEncoding.EncodeToString(keyBytes[:])

	req := fmt.Sprintf(
		"GET /ws?user=%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		url.QueryEscape(user), u.Host, key,
	)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		return nil, fmt.Errorf("ws handshake failed: %q (%v)", strings.TrimSpace(statusLine), err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	return &wsTestClient{conn: conn, reader: br}, nil
}

func (c *wsTestClient) readJSON(timeout time.Duration) (object, error) {
	deadline := time.Now().Add(timeout)
	for {
		_ = c.conn.SetReadDeadline(deadline)
		var head [2]byte
		if _, err := io.ReadFull(c.reader, head[:]); err != nil {
			return nil, err
		}
		opcode := head[0] & 0x0F
		length := uint64(head[1] & 0x7F)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.reader, ext[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(ext[:])
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(c.reader, payload); err != nil {
			return nil, err
		}
		if opcode == 0x9 || opcode == 0xA {
			continue
		}
		if opcode == 0x8 {
			return nil, io.EOF
		}
		var out object
		if err := json.Unmarshal(payload, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

func (c *wsTestClient) close() {
	// Send masked close frame (opcode 0x8, zero-length payload).
	_, _ = c.conn.Write([]byte{0x88, 0x80, 0, 0, 0, 0})
	_ = c.conn.Close()
}

func createDM(ctx lib.ScenarioContext, u1, u2 string) (string, lib.Reply) {
	r := ctx.Request("POST", "/api/conversations", object{"members": []string{u1, u2}})
	return r.Text("id"), r
}

// Scenarios lists every check for 04-chat.
var Scenarios = []lib.Scenario{
	{
		ID:    "send-and-receive",
		Group: "happy path",
		Title: "DM creation, message send, unread count and read ack",
		Why:   "Core messaging flow: idempotent DM creation, seq=1 assignment, unread tracking, and read watermark.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "a-"+unique(), "b-"+unique()
			convID, r1 := createDM(ctx, u1, u2)
			ctx.Check("Create 1:1 DM", "POST /api/conversations", "201", strconv.Itoa(r1.Status), r1.Status == 201 && convID != "")

			convID2, r2 := createDM(ctx, u2, u1)
			ctx.Check("Creating same DM is idempotent", "POST /api/conversations", "200 with same id", fmt.Sprintf("%d %s", r2.Status, convID2), r2.Status == 200 && convID2 == convID)

			msg := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "hello " + u2,
			})
			seq, _ := msg.Field("seq").(float64)
			ctx.Check("Send first message", "POST /api/messages", "201 seq=1", fmt.Sprintf("%d seq=%.0f", msg.Status, seq), msg.Status == 201 && seq == 1)

			list := ctx.Request("GET", "/api/conversations?user="+u2, nil)
			var unread float64 = -1
			if convs, ok := list.Field("conversations").([]any); ok && len(convs) > 0 {
				if first, ok := convs[0].(object); ok {
					unread, _ = first["unreadCount"].(float64)
				}
			}
			ctx.Check("Recipient sees unreadCount=1", "GET /api/conversations?user="+u2, "unreadCount=1", fmt.Sprintf("unreadCount=%.0f", unread), unread == 1)

			ack := ctx.Request("POST", "/api/conversations/"+convID+"/ack", object{"user": u2, "seq": 1, "kind": "read"})
			ctx.Check("Acknowledge read", "POST /api/conversations/{id}/ack", "200", strconv.Itoa(ack.Status), ack.Status == 200)

			listAfter := ctx.Request("GET", "/api/conversations?user="+u2, nil)
			unreadAfter := float64(-1)
			if convs, ok := listAfter.Field("conversations").([]any); ok && len(convs) > 0 {
				if first, ok := convs[0].(object); ok {
					unreadAfter, _ = first["unreadCount"].(float64)
				}
			}
			ctx.Check("Unread count resets to 0", "GET /api/conversations?user="+u2, "unreadCount=0", fmt.Sprintf("unreadCount=%.0f", unreadAfter), unreadAfter == 0)
		},
	},
	{
		ID:    "cross-instance",
		Group: "happy path",
		Title: "Real-time WebSocket delivery across instances",
		Why:   "Valkey Pub/Sub routes messages from whichever chat instance handles the POST to whichever instance holds the recipient's WebSocket.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "ws1-"+unique(), "ws2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			ws, err := dialWS(u2)
			if err != nil {
				ctx.Check("Connect recipient WebSocket", "GET /ws?user="+u2, "101 Switching Protocols", err.Error(), false)
				return
			}
			defer ws.close()

			hello, err := ws.readJSON(2 * time.Second)
			ctx.Check("Receive connected frame", "WS read", "type=connected", fmt.Sprintf("%v (%v)", hello["type"], err), err == nil && hello["type"] == "connected")

			wantBody := "realtime-" + unique()
			send := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": wantBody,
			})
			ctx.Check("Send message via HTTP", "POST /api/messages", "201", strconv.Itoa(send.Status), send.Status == 201)

			var gotBody string
			var gotType string
			for range 5 {
				ev, rErr := ws.readJSON(2 * time.Second)
				if rErr != nil {
					break
				}
				if ev["type"] == "message" {
					gotType = "message"
					if m, ok := ev["message"].(object); ok {
						gotBody, _ = m["body"].(string)
					}
					break
				}
			}
			ctx.Check("Recipient receives message over WebSocket", "WS push", "type=message body="+wantBody, fmt.Sprintf("type=%s body=%s", gotType, gotBody), gotType == "message" && gotBody == wantBody)
		},
	},
	{
		ID:    "presence",
		Group: "happy path",
		Title: "Ephemeral presence tracks WebSocket lifecycle",
		Why:   "Connecting sets presence:<user> in Valkey; closing clears it without touching PostgreSQL.",
		Run: func(ctx lib.ScenarioContext) {
			u := "pres-" + unique()
			ws, err := dialWS(u)
			if err != nil {
				ctx.Check("Connect WebSocket", "GET /ws?user="+u, "101", err.Error(), false)
				return
			}
			_, _ = ws.readJSON(2 * time.Second)

			on := ctx.Request("GET", "/api/presence/"+u, nil)
			online, _ := on.Field("online").(bool)
			ctx.Check("User is online while connected", "GET /api/presence/"+u, "200 online=true", fmt.Sprintf("%d online=%v", on.Status, online), on.Status == 200 && online)

			ws.close()
			ctx.Sleep(150)

			off := ctx.Request("GET", "/api/presence/"+u, nil)
			onlineAfter, _ := off.Field("online").(bool)
			ctx.Check("User is offline after disconnect", "GET /api/presence/"+u, "200 online=false", fmt.Sprintf("%d online=%v", off.Status, onlineAfter), off.Status == 200 && !onlineAfter)
		},
	},
	{
		ID:    "offline-catchup",
		Group: "happy path",
		Title: "Offline catch-up returns missed messages in exact order",
		Why:   "Clients that were offline fetch missed messages via after_seq without gaps.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "off1-"+unique(), "off2-"+unique()
			convID, _ := createDM(ctx, u1, u2)
			for i := 1; i <= 3; i++ {
				ctx.Request("POST", "/api/messages", object{
					"conversationId": convID, "sender": u1, "body": fmt.Sprintf("msg-%d", i),
				})
			}

			res := ctx.Request("GET", fmt.Sprintf("/api/conversations/%s/messages?user=%s&after_seq=1", convID, u2), nil)
			msgs, _ := res.Field("messages").([]any)
			var seqs []int
			for _, raw := range msgs {
				if m, ok := raw.(object); ok {
					if s, ok := m["seq"].(float64); ok {
						seqs = append(seqs, int(s))
					}
				}
			}
			ctx.Check("Catch-up after_seq=1 returns seq [2, 3]", "GET .../messages?after_seq=1", "[2 3]", fmt.Sprintf("%v", seqs), slices.Equal(seqs, []int{2, 3}))
		},
	},
	{
		ID:    "idempotency",
		Group: "happy path",
		Title: "Retrying with clientMsgId never duplicates a message",
		Why:   "The (conversation_id, sender_id, client_msg_id) unique constraint makes client retries safe.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "idem1-"+unique(), "idem2-"+unique()
			convID, _ := createDM(ctx, u1, u2)
			cmid := "cmid-" + unique()

			first := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "once", "clientMsgId": cmid,
			})
			second := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "once", "clientMsgId": cmid,
			})
			ctx.Check("First send returns 201", "POST /api/messages", "201", strconv.Itoa(first.Status), first.Status == 201)
			ctx.Check("Retry returns 200 with same message ID", "POST /api/messages (retry)", "200 "+first.Text("id"), fmt.Sprintf("%d %s", second.Status, second.Text("id")), second.Status == 200 && second.Text("id") == first.Text("id"))

			hist := ctx.Request("GET", fmt.Sprintf("/api/conversations/%s/messages?user=%s", convID, u1), nil)
			msgs, _ := hist.Field("messages").([]any)
			ctx.Check("History contains exactly 1 message", "GET .../messages", "1 message", fmt.Sprintf("%d messages", len(msgs)), len(msgs) == 1)
		},
	},
	{
		ID:    "bad-input",
		Group: "bad input",
		Title: "Invalid payloads and non-member access are rejected",
		Why:   "Input is validated at the edge (400) and membership is enforced per conversation (403/404).",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2, stranger := "bi1-"+unique(), "bi2-"+unique(), "stranger-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			empty := ctx.Request("POST", "/api/messages", object{"conversationId": convID, "sender": u1, "body": ""})
			ctx.Check("Empty message body is rejected", "POST /api/messages", "400", strconv.Itoa(empty.Status), empty.Status == 400)

			missingUser := ctx.Request("GET", "/api/conversations", nil)
			ctx.Check("Missing user query is rejected", "GET /api/conversations", "400", strconv.Itoa(missingUser.Status), missingUser.Status == 400)

			nonMember := ctx.Request("POST", "/api/messages", object{"conversationId": convID, "sender": stranger, "body": "intrude"})
			ctx.Check("Non-member cannot send", "POST /api/messages", "403", strconv.Itoa(nonMember.Status), nonMember.Status == 403)

			notFound := ctx.Request("GET", "/api/conversations/conv_missing/messages?user="+u1, nil)
			ctx.Check("Unknown conversation returns 404", "GET .../messages", "404", strconv.Itoa(notFound.Status), notFound.Status == 404)
		},
	},
	{
		ID:    "ordering",
		Group: "scale",
		Title: "20 concurrent sends produce gap-free seq 1..20",
		Why:   "Row-level locking on conversations.last_seq guarantees strict per-conversation total order under concurrency.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "ord1-"+unique(), "ord2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			const total = 20
			replies := parallel(total, func(i int) lib.Reply {
				sender := u1
				if i%2 == 1 {
					sender = u2
				}
				return ctx.Request("POST", "/api/messages", object{
					"conversationId": convID, "sender": sender, "body": fmt.Sprintf("concurrent-%d", i),
				})
			})
			okCount := 0
			for _, r := range replies {
				if r.Status == 201 {
					okCount++
				}
			}
			ctx.Check("All 20 concurrent sends persist", "20x POST /api/messages", "20x 201", fmt.Sprintf("%dx 201", okCount), okCount == total)

			hist := ctx.Request("GET", fmt.Sprintf("/api/conversations/%s/messages?user=%s&limit=50", convID, u1), nil)
			msgs, _ := hist.Field("messages").([]any)
			ordered := len(msgs) == total
			for i, raw := range msgs {
				m, _ := raw.(object)
				seq, _ := m["seq"].(float64)
				if int(seq) != i+1 {
					ordered = false
					break
				}
			}
			ctx.Check("History has gap-free seq 1..20", "GET .../messages", "20 messages seq 1..20", fmt.Sprintf("%d messages ordered=%v", len(msgs), ordered), ordered)
		},
	},
	{
		ID:    "latency",
		Group: "scale",
		Title: "25 message sends stay under 50 ms p95",
		Why:   "Transactional seq allocation + Valkey Pub/Sub stays fast inside the lab.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "lat1-"+unique(), "lat2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			latencies := make([]float64, 0, 25)
			for i := range 25 {
				r := ctx.Request("POST", "/api/messages", object{
					"conversationId": convID, "sender": u1, "body": fmt.Sprintf("lat-%d", i),
				})
				if r.Status == 201 {
					latencies = append(latencies, r.Ms)
				}
			}
			slices.Sort(latencies)
			p95 := 999.0
			if len(latencies) > 0 {
				idx := int(float64(len(latencies)-1) * 0.95)
				p95 = latencies[idx]
			}
			ctx.Check("p95 send latency < 50 ms", "25x POST /api/messages", "< 50 ms", fmt.Sprintf("%.1f ms", p95), len(latencies) == 25 && p95 < 50)
		},
	},
	{
		ID:    "cache-down",
		Group: "failure",
		Title: "Valkey outage degrades presence without losing durable messages",
		Why:   "PostgreSQL is the durable store; Valkey is only for real-time push and ephemeral presence.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "cd1-"+unique(), "cd2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			ctx.Fault("cache", "down", 0)
			defer ctx.Fault("cache", "up", 0)

			pres := ctx.Request("GET", "/api/presence/"+u1, nil)
			ctx.Check("Presence returns 503 while Valkey is down", "GET /api/presence/"+u1, "503", strconv.Itoa(pres.Status), pres.Status == 503)

			send := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "during-valkey-outage",
			})
			ctx.Check("Durable message write still succeeds", "POST /api/messages", "201", strconv.Itoa(send.Status), send.Status == 201)

			ctx.Fault("cache", "up", 0)
			ctx.WaitHealthy()

			presAfter := ctx.Request("GET", "/api/presence/"+u1, nil)
			ctx.Check("Presence recovers after heal", "GET /api/presence/"+u1, "200", strconv.Itoa(presAfter.Status), presAfter.Status == 200)
		},
	},
	{
		ID:    "slow-cache",
		Group: "failure",
		Title: "Slow Valkey times out at 150 ms without stalling sends",
		Why:   "A 150 ms Valkey timeout bounds the latency impact of a degraded cache.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "sc1-"+unique(), "sc2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			ctx.Fault("cache", "slow", 400)
			defer ctx.Fault("cache", "up", 0)

			send := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "during-slow-valkey",
			})
			ctx.Check("Send succeeds within 350 ms despite 400 ms Valkey delay", "POST /api/messages", "201 (< 350 ms)", fmt.Sprintf("%d (%.1f ms)", send.Status, send.Ms), send.Status == 201 && send.Ms < 350)

			ctx.Fault("cache", "up", 0)
			ctx.WaitHealthy()
		},
	},
	{
		ID:    "database-down",
		Group: "failure",
		Title: "PostgreSQL outage refuses durable writes with 503 and recovers",
		Why:   "Never acknowledge a message as sent if PostgreSQL could not persist it.",
		Run: func(ctx lib.ScenarioContext) {
			u1, u2 := "dd1-"+unique(), "dd2-"+unique()
			convID, _ := createDM(ctx, u1, u2)

			ctx.Fault("database", "down", 0)
			defer ctx.Fault("database", "up", 0)

			send := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "should-fail",
			})
			ctx.Check("Send refuses with 503 while PostgreSQL is down", "POST /api/messages", "503", strconv.Itoa(send.Status), send.Status == 503)

			ctx.Fault("database", "up", 0)
			ctx.WaitHealthy()

			sendAfter := ctx.Request("POST", "/api/messages", object{
				"conversationId": convID, "sender": u1, "body": "after-recovery",
			})
			ctx.Check("Send succeeds after PostgreSQL recovers", "POST /api/messages", "201", strconv.Itoa(sendAfter.Status), sendAfter.Status == 201)
		},
	},
}
