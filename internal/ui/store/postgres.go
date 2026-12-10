package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is a Store in a PostgreSQL database.
type Postgres struct{ pool *pgxpool.Pool }

// schema creates what the store needs; running it again changes nothing.
// A database from before WaaS delivered has its records in "deployments":
// that table, its sequence and indexes are renamed, the rows kept.
const schema = `
DO $$
BEGIN
	IF to_regclass('deployments') IS NOT NULL AND to_regclass('deliveries') IS NULL THEN
		ALTER TABLE deployments RENAME TO deliveries;
		ALTER SEQUENCE IF EXISTS deployments_id_seq RENAME TO deliveries_id_seq;
		ALTER INDEX IF EXISTS deployments_at RENAME TO deliveries_at;
		ALTER INDEX IF EXISTS deployments_place RENAME TO deliveries_place;
	END IF;
END $$;
CREATE TABLE IF NOT EXISTS deliveries (
	id               bigserial PRIMARY KEY,
	at               timestamptz NOT NULL,
	environment      text NOT NULL,
	service          text NOT NULL,
	service_type     text NOT NULL DEFAULT '',
	status           text NOT NULL,
	outcome          text NOT NULL DEFAULT '',
	duration_seconds integer NOT NULL DEFAULT 0,
	commit_hash      text NOT NULL DEFAULT '',
	commit_author    text NOT NULL DEFAULT '',
	commit_message   text NOT NULL DEFAULT '',
	run_url      text NOT NULL DEFAULT '',
	image_tag        text NOT NULL DEFAULT '',
	run_id      text NOT NULL DEFAULT '',
	triggered_by     text NOT NULL DEFAULT '',
	written_by       text NOT NULL DEFAULT '',
	received_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS deliveries_at ON deliveries (at DESC);
CREATE INDEX IF NOT EXISTS deliveries_place ON deliveries (environment, service, at DESC);
`

// columns are the columns a Record is read from, in scan order.
const columns = `id, at, environment, service, service_type, status, outcome, duration_seconds,
	commit_hash, commit_author, commit_message, run_url, image_tag, run_id, triggered_by, written_by`

// Open connects to the database at url and creates the table if it's
// missing.
func Open(ctx context.Context, url string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	if _, err := pool.Exec(ctx, schema); err != nil {
		pool.Close()
		return nil, fmt.Errorf("creating the deliveries table: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

// Close closes the connections.
func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) Add(ctx context.Context, r Record) (Record, error) {
	d := r.Delivery
	err := p.pool.QueryRow(ctx, `INSERT INTO deliveries (at, environment, service, service_type, status, outcome,
		duration_seconds, commit_hash, commit_author, commit_message, run_url, image_tag, run_id, triggered_by, written_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
		r.At, d.Environment, d.Service, d.ServiceType, d.Status, d.Outcome, d.Duration, d.Commit, d.Author,
		d.Message, d.RunURL, d.ImageTag, d.RunID, d.TriggeredBy, r.WrittenBy).Scan(&r.ID)
	if err != nil {
		return Record{}, fmt.Errorf("storing the delivery: %w", err)
	}
	return r, nil
}

func (p *Postgres) List(ctx context.Context, f Filter) ([]Record, error) {
	var where []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.Environment != "" {
		add("environment = $%d", f.Environment)
	}
	if f.Service != "" {
		add("service = $%d", f.Service)
	}
	if f.Status != "" {
		add("status = $%d", f.Status)
	}
	if !f.Since.IsZero() {
		add("at >= $%d", f.Since)
	}
	q := "SELECT " + columns + " FROM deliveries"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY at DESC, id DESC"
	if f.Limit > 0 {
		args = append(args, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if f.Offset > 0 {
		args = append(args, f.Offset)
		q += fmt.Sprintf(" OFFSET $%d", len(args))
	}
	return p.query(ctx, q, args...)
}

func (p *Postgres) Current(ctx context.Context) ([]Record, error) {
	return p.query(ctx, `SELECT `+columns+` FROM (
		SELECT DISTINCT ON (environment, service) * FROM deliveries
		WHERE status = 'success' ORDER BY environment, service, at DESC, id DESC
	) latest ORDER BY environment, service`)
}

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

func (p *Postgres) query(ctx context.Context, q string, args ...any) ([]Record, error) {
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("reading deliveries: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Record, error) {
		var r Record
		d := &r.Delivery
		err := row.Scan(&r.ID, &r.At, &d.Environment, &d.Service, &d.ServiceType, &d.Status, &d.Outcome, &d.Duration,
			&d.Commit, &d.Author, &d.Message, &d.RunURL, &d.ImageTag, &d.RunID, &d.TriggeredBy, &r.WrittenBy)
		r.At = r.At.UTC()
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("reading deliveries: %w", err)
	}
	return out, nil
}
