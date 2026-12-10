// PostgreSQL access: the system of record.
package shortener

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sdlab/platform/lib"
	urlshortener "sdlab/systems/01-url-shortener"
)

// Link is one stored link.
type Link struct {
	Code      string     `json:"code"`
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// Recent is a link with its click count.
type Recent struct {
	Code      string     `json:"code"`
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Clicks    int        `json:"clicks"`
}

// Store reads and writes links. Every call has a timeout.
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

// Migrate creates the schema.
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
	_, err = conn.Exec(ctx, "BEGIN; SELECT pg_advisory_xact_lock(1001);\n"+urlshortener.Schema+"\nCOMMIT;")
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

// NextSequence returns the next number for a generated code.
func (s *Store) NextSequence(ctx context.Context) (n int64, err error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, "SELECT nextval('link_seq')").Scan(&n)
	return
}

const columns = "code, url, expires_at, created_at"

func (s *Store) one(ctx context.Context, sql string, args ...any) (*Link, error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	var l Link
	err := s.pool.QueryRow(ctx, sql, args...).Scan(&l.Code, &l.URL, &l.ExpiresAt, &l.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// InsertLink returns nil when the code is already taken.
func (s *Store) InsertLink(ctx context.Context, code, url string, ttlSeconds *float64) (*Link, error) {
	return s.one(ctx, `INSERT INTO links (code, url, expires_at)
		VALUES ($1, $2, now() + make_interval(secs => $3))
		ON CONFLICT (code) DO NOTHING RETURNING `+columns, code, url, ttlSeconds)
}

// FindLink returns nil when there is no such code.
func (s *Store) FindLink(ctx context.Context, code string) (*Link, error) {
	return s.one(ctx, "SELECT "+columns+" FROM links WHERE code = $1", code)
}

// RecentLinks returns the newest links with their click counts.
func (s *Store) RecentLinks(ctx context.Context, limit int) ([]Recent, error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT l.code, l.url, l.expires_at, count(c.event_id)::int
		FROM links l LEFT JOIN clicks c USING (code)
		GROUP BY l.code ORDER BY l.created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Recent])
}

// ClickCount returns the number of saved clicks.
func (s *Store) ClickCount(ctx context.Context, code string) (n int, err error) {
	ctx, cancel := deadline(ctx)
	defer cancel()
	err = s.pool.QueryRow(ctx, "SELECT count(*)::int FROM clicks WHERE code = $1", code).Scan(&n)
	return
}

// SaveClicks stores click events. An event that was already saved is skipped.
func (s *Store) SaveClicks(ctx context.Context, ids, codes []string, times []time.Time) error {
	ctx, cancel := deadline(ctx)
	defer cancel()
	_, err := s.pool.Exec(ctx, `INSERT INTO clicks (event_id, code, clicked_at)
		SELECT * FROM unnest($1::text[], $2::text[], $3::timestamptz[])
		ON CONFLICT (event_id) DO NOTHING`, ids, codes, times)
	return err
}
