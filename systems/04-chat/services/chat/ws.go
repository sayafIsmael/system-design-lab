package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// wsConn represents a single hijacked RFC 6455 WebSocket connection.
type wsConn struct {
	user   string
	conn   net.Conn
	reader *bufio.Reader
	sendCh chan []byte
	closed atomic.Bool
	once   sync.Once
}

func newWSConn(user string, conn net.Conn, reader *bufio.Reader) *wsConn {
	return &wsConn{
		user:   user,
		conn:   conn,
		reader: reader,
		sendCh: make(chan []byte, 64),
	}
}

func (c *wsConn) enqueue(frame []byte) bool {
	if c.closed.Load() {
		return false
	}
	select {
	case c.sendCh <- frame:
		return true
	default:
		// Drop slow consumer rather than blocking broadcast loops.
		return false
	}
}

func (c *wsConn) close() {
	c.once.Do(func() {
		c.closed.Store(true)
		close(c.sendCh)
		_ = c.conn.Close()
	})
}

// hub tracks local WebSocket connections on this chat instance.
type hub struct {
	mu    sync.RWMutex
	conns map[string]map[*wsConn]struct{}
	count atomic.Int64
}

func newHub() *hub {
	return &hub{conns: make(map[string]map[*wsConn]struct{})}
}

func (h *hub) add(c *wsConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.conns[c.user]
	first := len(set) == 0
	if set == nil {
		set = make(map[*wsConn]struct{})
		h.conns[c.user] = set
	}
	set[c] = struct{}{}
	h.count.Add(1)
	return first
}

func (h *hub) remove(c *wsConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.conns[c.user]
	if _, ok := set[c]; !ok {
		return false
	}
	delete(set, c)
	h.count.Add(-1)
	last := len(set) == 0
	if last {
		delete(h.conns, c.user)
	}
	return last
}

func (h *hub) activeUsers() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	users := make([]string, 0, len(h.conns))
	for u := range h.conns {
		users = append(users, u)
	}
	return users
}

func (h *hub) deliver(users []string, payload []byte) int {
	frame := encodeWSFrame(0x1, payload)
	h.mu.RLock()
	var targets []*wsConn
	for _, u := range users {
		for c := range h.conns[u] {
			targets = append(targets, c)
		}
	}
	h.mu.RUnlock()

	sent := 0
	for _, c := range targets {
		if c.enqueue(frame) {
			sent++
		}
	}
	return sent
}

func (h *hub) connections() int64 {
	return h.count.Load()
}

// upgradeWS validates the HTTP upgrade request and performs the RFC 6455 handshake.
func upgradeWS(w http.ResponseWriter, r *http.Request) (net.Conn, *bufio.Reader, error) {
	if !headerContainsToken(r.Header.Get("Connection"), "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return nil, nil, errors.New("missing websocket upgrade headers")
	}
	if strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		return nil, nil, errors.New("unsupported Sec-WebSocket-Version")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, nil, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, nil, err
	}

	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := conn.Write([]byte(resp)); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, rw.Reader, nil
}

func headerContainsToken(header, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

// encodeWSFrame builds an unmasked server->client RFC 6455 frame.
func encodeWSFrame(opcode byte, payload []byte) []byte {
	n := len(payload)
	var header []byte
	switch {
	case n < 126:
		header = []byte{0x80 | opcode, byte(n)}
	case n <= 65535:
		header = make([]byte, 4)
		header[0] = 0x80 | opcode
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
	default:
		header = make([]byte, 10)
		header[0] = 0x80 | opcode
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
	}
	frame := make([]byte, len(header)+n)
	copy(frame, header)
	copy(frame[len(header):], payload)
	return frame
}

const maxWSFrameBytes = 64 * 1024

// readWSFrame reads a single RFC 6455 frame from the client.
func readWSFrame(r *bufio.Reader) (opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	opcode = head[0] & 0x0F
	masked := (head[1] & 0x80) != 0
	length := uint64(head[1] & 0x7F)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	if length > maxWSFrameBytes {
		return 0, nil, errors.New("frame too large")
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(r, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}

	payload = make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return opcode, payload, nil
}

func writeWSLoop(c *wsConn) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	defer c.close()

	for {
		select {
		case frame, ok := <-c.sendCh:
			if !ok {
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := c.conn.Write(frame); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := c.conn.Write(encodeWSFrame(0x9, []byte("hb"))); err != nil {
				return
			}
		}
	}
}
