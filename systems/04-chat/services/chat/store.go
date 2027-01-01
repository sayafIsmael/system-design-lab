package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"sdlab/platform/lib"
)

type Message struct {
	ID             string    `json:"id"`
	ConversationID string    `json:"conversationId"`
	Seq            int64     `json:"seq"`
	SenderID       string    `json:"senderId"`
	ClientMsgID    string    `json:"clientMsgId,omitempty"`
	Body           string    `json:"body"`
	CreatedAt      time.Time `json:"createdAt"`
}

type Conversation struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Name        string    `json:"name"`
	LastSeq     int64     `json:"lastSeq"`
	UnreadCount int64     `json:"unreadCount"`
	Members     []string  `json:"members"`
	LastMessage *Message  `json:"lastMessage,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

type AckResult struct {
	ConversationID   string `json:"conversationId"`
	User             string `json:"user"`
	Seq              int64  `json:"seq"`
	Kind             string `json:"kind"`
	LastDeliveredSeq int64  `json:"lastDeliveredSeq"`
	LastReadSeq      int64  `json:"lastReadSeq"`
}

type store struct {
	pool *pgxpool.Pool
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func dbErr(err error) error {
	if err == nil {
		return nil
	}
	var httpErr *lib.HTTPError
	if errors.As(err, &httpErr) {
		return err
	}
	return lib.Fail(503, "Database unavailable")
}

func (s *store) ping(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	return s.pool.Ping(c)
}

func (s *store) createConversation(ctx context.Context, name string, members []string) (Conversation, bool, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	kind := "group"
	var dmKey *string
	if len(members) == 2 && name == "" {
		kind = "dm"
		sorted := []string{members[0], members[1]}
		sort.Strings(sorted)
		k := sorted[0] + ":" + sorted[1]
		dmKey = &k
	}

	tx, err := s.pool.Begin(c)
	if err != nil {
		return Conversation{}, false, dbErr(err)
	}
	defer func() { _ = tx.Rollback(c) }()

	if dmKey != nil {
		var existing Conversation
		err := tx.QueryRow(c,
			`SELECT id, kind, name, last_seq, created_at FROM conversations WHERE dm_key = $1`,
			*dmKey,
		).Scan(&existing.ID, &existing.Kind, &existing.Name, &existing.LastSeq, &existing.CreatedAt)
		if err == nil {
			existing.Members = members
			if err := tx.Commit(c); err != nil {
				return Conversation{}, false, dbErr(err)
			}
			return existing, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Conversation{}, false, dbErr(err)
		}
	}

	conv := Conversation{
		ID:      newID("conv"),
		Kind:    kind,
		Name:    name,
		Members: members,
	}
	err = tx.QueryRow(c,
		`INSERT INTO conversations (id, kind, name, dm_key, last_seq) VALUES ($1, $2, $3, $4, 0) RETURNING created_at`,
		conv.ID, conv.Kind, conv.Name, dmKey,
	).Scan(&conv.CreatedAt)
	if err != nil {
		return Conversation{}, false, dbErr(err)
	}

	for _, m := range members {
		if _, err := tx.Exec(c,
			`INSERT INTO conversation_members (conversation_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			conv.ID, m,
		); err != nil {
			return Conversation{}, false, dbErr(err)
		}
	}

	if err := tx.Commit(c); err != nil {
		return Conversation{}, false, dbErr(err)
	}
	return conv, true, nil
}

func (s *store) listConversations(ctx context.Context, user string) ([]Conversation, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	rows, err := s.pool.Query(c, `
		SELECT c.id, c.kind, c.name, c.last_seq,
		       GREATEST(0, c.last_seq - cm.last_read_seq) AS unread,
		       c.created_at
		FROM conversations c
		JOIN conversation_members cm ON cm.conversation_id = c.id
		WHERE cm.user_id = $1
		ORDER BY c.created_at DESC
	`, user)
	if err != nil {
		return nil, dbErr(err)
	}
	defer rows.Close()

	convs := make([]Conversation, 0)
	for rows.Next() {
		var conv Conversation
		if err := rows.Scan(&conv.ID, &conv.Kind, &conv.Name, &conv.LastSeq, &conv.UnreadCount, &conv.CreatedAt); err != nil {
			return nil, dbErr(err)
		}
		convs = append(convs, conv)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(err)
	}

	for i := range convs {
		members, err := s.getMembers(c, convs[i].ID)
		if err != nil {
			return nil, dbErr(err)
		}
		convs[i].Members = members

		if convs[i].LastSeq > 0 {
			var msg Message
			var clientMsgID *string
			err := s.pool.QueryRow(c, `
				SELECT id, conversation_id, seq, sender_id, client_msg_id, body, created_at
				FROM messages
				WHERE conversation_id = $1 AND seq = $2
			`, convs[i].ID, convs[i].LastSeq).Scan(
				&msg.ID, &msg.ConversationID, &msg.Seq, &msg.SenderID, &clientMsgID, &msg.Body, &msg.CreatedAt,
			)
			if err == nil {
				if clientMsgID != nil {
					msg.ClientMsgID = *clientMsgID
				}
				convs[i].LastMessage = &msg
			}
		}
	}
	return convs, nil
}

func (s *store) getMembers(ctx context.Context, conversationID string) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT user_id FROM conversation_members WHERE conversation_id = $1 ORDER BY user_id ASC`,
		conversationID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		members = append(members, u)
	}
	return members, rows.Err()
}

func (s *store) checkMembership(ctx context.Context, tx pgx.Tx, conversationID, user string) error {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM conversations WHERE id = $1)`, conversationID).Scan(&exists)
	if err != nil {
		return dbErr(err)
	}
	if !exists {
		return lib.Fail(404, "Conversation not found")
	}
	var isMember bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM conversation_members WHERE conversation_id = $1 AND user_id = $2)`,
		conversationID, user,
	).Scan(&isMember)
	if err != nil {
		return dbErr(err)
	}
	if !isMember {
		return lib.Fail(403, "User is not a member of this conversation")
	}
	return nil
}

func (s *store) sendMessage(ctx context.Context, conversationID, sender, body, clientMsgID string) (Message, []string, bool, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	tx, err := s.pool.Begin(c)
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}
	defer func() { _ = tx.Rollback(c) }()

	// Lock the conversation row to serialize per-conversation seq allocation.
	var lastSeq int64
	err = tx.QueryRow(c, `SELECT last_seq FROM conversations WHERE id = $1 FOR UPDATE`, conversationID).Scan(&lastSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, nil, false, lib.Fail(404, "Conversation not found")
	}
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}

	var isMember bool
	err = tx.QueryRow(c,
		`SELECT EXISTS(SELECT 1 FROM conversation_members WHERE conversation_id = $1 AND user_id = $2)`,
		conversationID, sender,
	).Scan(&isMember)
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}
	if !isMember {
		return Message{}, nil, false, lib.Fail(403, "Sender is not a member of this conversation")
	}

	if clientMsgID != "" {
		var existing Message
		var cmid *string
		err := tx.QueryRow(c, `
			SELECT id, conversation_id, seq, sender_id, client_msg_id, body, created_at
			FROM messages
			WHERE conversation_id = $1 AND sender_id = $2 AND client_msg_id = $3
		`, conversationID, sender, clientMsgID).Scan(
			&existing.ID, &existing.ConversationID, &existing.Seq, &existing.SenderID, &cmid, &existing.Body, &existing.CreatedAt,
		)
		if err == nil {
			if cmid != nil {
				existing.ClientMsgID = *cmid
			}
			_ = tx.Commit(c)
			return existing, nil, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Message{}, nil, false, dbErr(err)
		}
	}

	var nextSeq int64
	err = tx.QueryRow(c,
		`UPDATE conversations SET last_seq = last_seq + 1 WHERE id = $1 RETURNING last_seq`,
		conversationID,
	).Scan(&nextSeq)
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}

	var cmidPtr *string
	if clientMsgID != "" {
		cmidPtr = &clientMsgID
	}
	msg := Message{
		ID:             newID("msg"),
		ConversationID: conversationID,
		Seq:            nextSeq,
		SenderID:       sender,
		ClientMsgID:    clientMsgID,
		Body:           body,
	}
	err = tx.QueryRow(c, `
		INSERT INTO messages (id, conversation_id, seq, sender_id, client_msg_id, body)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, msg.ID, msg.ConversationID, msg.Seq, msg.SenderID, cmidPtr, msg.Body).Scan(&msg.CreatedAt)
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}

	rows, err := tx.Query(c,
		`SELECT user_id FROM conversation_members WHERE conversation_id = $1 ORDER BY user_id ASC`,
		conversationID,
	)
	if err != nil {
		return Message{}, nil, false, dbErr(err)
	}
	var members []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			rows.Close()
			return Message{}, nil, false, dbErr(err)
		}
		members = append(members, u)
	}
	rows.Close()

	if err := tx.Commit(c); err != nil {
		return Message{}, nil, false, dbErr(err)
	}
	return msg, members, true, nil
}

func (s *store) listMessages(ctx context.Context, conversationID, user string, afterSeq int64, limit int) ([]Message, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	tx, err := s.pool.Begin(c)
	if err != nil {
		return nil, dbErr(err)
	}
	defer func() { _ = tx.Rollback(c) }()

	if err := s.checkMembership(c, tx, conversationID, user); err != nil {
		return nil, err
	}

	rows, err := tx.Query(c, `
		SELECT id, conversation_id, seq, sender_id, client_msg_id, body, created_at
		FROM messages
		WHERE conversation_id = $1 AND seq > $2
		ORDER BY seq ASC
		LIMIT $3
	`, conversationID, afterSeq, limit)
	if err != nil {
		return nil, dbErr(err)
	}
	defer rows.Close()

	msgs := make([]Message, 0)
	for rows.Next() {
		var msg Message
		var cmid *string
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.Seq, &msg.SenderID, &cmid, &msg.Body, &msg.CreatedAt); err != nil {
			return nil, dbErr(err)
		}
		if cmid != nil {
			msg.ClientMsgID = *cmid
		}
		msgs = append(msgs, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(err)
	}
	_ = tx.Commit(c)
	return msgs, nil
}

func (s *store) ackConversation(ctx context.Context, conversationID, user string, seq int64, kind string) (AckResult, []string, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	tx, err := s.pool.Begin(c)
	if err != nil {
		return AckResult{}, nil, dbErr(err)
	}
	defer func() { _ = tx.Rollback(c) }()

	if err := s.checkMembership(c, tx, conversationID, user); err != nil {
		return AckResult{}, nil, err
	}

	var delivered, read int64
	if kind == "read" {
		err = tx.QueryRow(c, `
			UPDATE conversation_members
			SET last_delivered_seq = GREATEST(last_delivered_seq, $3),
			    last_read_seq = GREATEST(last_read_seq, $3)
			WHERE conversation_id = $1 AND user_id = $2
			RETURNING last_delivered_seq, last_read_seq
		`, conversationID, user, seq).Scan(&delivered, &read)
	} else {
		err = tx.QueryRow(c, `
			UPDATE conversation_members
			SET last_delivered_seq = GREATEST(last_delivered_seq, $3)
			WHERE conversation_id = $1 AND user_id = $2
			RETURNING last_delivered_seq, last_read_seq
		`, conversationID, user, seq).Scan(&delivered, &read)
	}
	if err != nil {
		return AckResult{}, nil, dbErr(err)
	}

	rows, err := tx.Query(c,
		`SELECT user_id FROM conversation_members WHERE conversation_id = $1 ORDER BY user_id ASC`,
		conversationID,
	)
	if err != nil {
		return AckResult{}, nil, dbErr(err)
	}
	var members []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			rows.Close()
			return AckResult{}, nil, dbErr(err)
		}
		members = append(members, u)
	}
	rows.Close()

	if err := tx.Commit(c); err != nil {
		return AckResult{}, nil, dbErr(err)
	}
	return AckResult{
		ConversationID:   conversationID,
		User:             user,
		Seq:              seq,
		Kind:             kind,
		LastDeliveredSeq: delivered,
		LastReadSeq:      read,
	}, members, nil
}
