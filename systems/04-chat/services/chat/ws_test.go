package main

import (
	"bufio"
	"bytes"
	"net"
	"testing"
)

func TestEncodeAndReadWSFrame(t *testing.T) {
	// Client -> server masked frame ("hello")
	payload := []byte("hello")
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	var raw bytes.Buffer
	raw.WriteByte(0x81) // FIN + text
	raw.WriteByte(0x80 | byte(len(payload)))
	raw.Write(mask[:])
	for i, b := range payload {
		raw.WriteByte(b ^ mask[i%4])
	}

	op, got, err := readWSFrame(bufio.NewReader(&raw))
	if err != nil {
		t.Fatalf("readWSFrame: %v", err)
	}
	if op != 0x1 || string(got) != "hello" {
		t.Fatalf("got opcode=%d payload=%q, want 1 %q", op, got, "hello")
	}

	// Server -> client unmasked frame (16-bit length)
	big := bytes.Repeat([]byte("a"), 300)
	encoded := encodeWSFrame(0x1, big)
	op2, got2, err := readWSFrame(bufio.NewReader(bytes.NewReader(encoded)))
	if err != nil {
		t.Fatalf("readWSFrame(16-bit): %v", err)
	}
	if op2 != 0x1 || !bytes.Equal(got2, big) {
		t.Fatalf("16-bit roundtrip mismatch: len=%d", len(got2))
	}
}

func TestHubAddRemoveDeliver(t *testing.T) {
	h := newHub()
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	ws := newWSConn("alice", c1, bufio.NewReader(c1))
	if first := h.add(ws); !first {
		t.Fatal("expected first connection for alice")
	}
	if h.connections() != 1 {
		t.Fatalf("connections = %d, want 1", h.connections())
	}
	if sent := h.deliver([]string{"alice", "bob"}, []byte(`{"type":"ping"}`)); sent != 1 {
		t.Fatalf("deliver = %d, want 1", sent)
	}
	if last := h.remove(ws); !last {
		t.Fatal("expected last connection for alice")
	}
	if h.connections() != 0 {
		t.Fatalf("connections = %d, want 0", h.connections())
	}
}

func TestValidUser(t *testing.T) {
	for _, good := range []string{"alice", "bob_1", "user-2.test"} {
		if !validUser(good) {
			t.Errorf("validUser(%q) = false, want true", good)
		}
	}
	for _, bad := range []string{"", "alice bob", "alice/bob", "a?b"} {
		if validUser(bad) {
			t.Errorf("validUser(%q) = true, want false", bad)
		}
	}
}
