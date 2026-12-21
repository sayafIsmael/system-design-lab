// PostgreSQL access: the system of record for rules.
package limiter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sdlab/platform/lib"
	ratelimiter "sdlab/systems/02-rate-limiter"
)

// ErrProtected is returned when someone tries to delete the default rule.
var ErrProtected = errors.New("the default rule cannot be deleted")

// Store reads and writes rules. Every call has a timeout.
type Store struct{ pool *pgxpool.Pool }

const queryTimeout = 3 * time.Second

// NewStore prepares a pool. It does not connect until first use.
func NewStore() (*Store, error) {
	config, err := pgxpool.ParseConfig(lib.Str("DATABASE_URL", "postgres://lab:lab@localhost:5432/lab"))
	if err != nil {
		return nil, err
	}
	config.MaxConns = 10
	config.ConnConfig.ConnectTimeout = 800 * time.Millisecond
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, err
	}
	return &Store{pool}, nil
}

func deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, queryTimeout)
}

// Migrate creates the schema and the default rule.
func (s *Store) Migrate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	// Several instances start together; the advisory lock lets one migrate at a time.
	// Sent as one batch, so the lock is released even if a statement fails.
	_, err = conn.Exec(ctx, "BEGIN; SELECT pg_advisory_xact_lock(1002);\n"+ratelimiter.Schema+"\nCOMMIT;")
	if err != nil {
		_, _ = conn.Exec(ctx, "ROLLBACK")
	}
	return err
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := deadline(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, "SELECT 1")
	return err
}

// Fingerprint changes whenever a rule is added, changed or deleted. Instances compare it every
// second and read the rules only when it moved, so an idle system costs one tiny query (ADR 0004).
func (s *Store) Fingerprint(ctx context.Context) (version string, err error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, "SELECT count(*)::text || ':' || coalesce(max(updated_at)::text, '') FROM rules").Scan(&version)
	return
}

const columns = "id, name, key_type, route_pattern, capacity, refill_per_s, fail_mode, updated_at"

func scan(row pgx.Row, extra ...any) (Rule, error) {
	var r Rule
	err := row.Scan(append([]any{&r.ID, &r.Name, &r.KeyType, &r.RoutePattern, &r.Capacity, &r.RefillPerSec, &r.FailMode, &r.UpdatedAt}, extra...)...)
	return r, err
}

// List returns every rule, by name.
func (s *Store) List(ctx context.Context) ([]Rule, error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, "SELECT "+columns+" FROM rules ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []Rule{}
	for rows.Next() {
		rule, err := scan(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func newID() string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return "rule_" + hex.EncodeToString(raw)
}

// Upsert creates the rule, or updates the one with the same name and keeps its id, so sending
// the same request twice leaves one rule. The bool is true when the rule is new.
func (s *Store) Upsert(ctx context.Context, n NewRule) (Rule, bool, error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	var created bool
	rule, err := scan(s.pool.QueryRow(ctx, `INSERT INTO rules (id, name, key_type, route_pattern, capacity, refill_per_s, fail_mode)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (name) DO UPDATE SET key_type = EXCLUDED.key_type, route_pattern = EXCLUDED.route_pattern,
			capacity = EXCLUDED.capacity, refill_per_s = EXCLUDED.refill_per_s, fail_mode = EXCLUDED.fail_mode, updated_at = now()
		RETURNING `+columns+`, (xmax = 0)`,
		newID(), n.Name, n.KeyType, n.RoutePattern, n.Capacity, n.RefillPerSec, n.FailMode), &created)
	return rule, created, err
}

// Delete removes a rule. It returns false when there is no such rule and ErrProtected for the default rule.
func (s *Store) Delete(ctx context.Context, id string) (bool, error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, "DELETE FROM rules WHERE id = $1 AND name <> $2", id, DefaultRuleName)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM rules WHERE id = $1)", id).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, ErrProtected
	}
	return false, nil
}
