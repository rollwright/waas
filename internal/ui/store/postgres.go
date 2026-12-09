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
const schema = `
CREATE TABLE IF NOT EXISTS deployments (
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
CREATE INDEX IF NOT EXISTS deployments_at ON deployments (at DESC);
CREATE INDEX IF NOT EXISTS deployments_place ON deployments (environment, service, at DESC);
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
		return nil, fmt.Errorf("creating the deployments table: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

// Close closes the connections.
func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) Add(ctx context.Context, r Record) (Record, error) {
	d := r.Deployment
	err := p.pool.QueryRow(ctx, `INSERT INTO deployments (at, environment, service, service_type, status, outcome,
		duration_seconds, commit_hash, commit_author, commit_message, run_url, image_tag, run_id, triggered_by, written_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
		r.At, d.Environment, d.Service, d.ServiceType, d.Status, d.Outcome, d.Duration, d.Commit, d.Author,
		d.Message, d.RunURL, d.ImageTag, d.RunID, d.TriggeredBy, r.WrittenBy).Scan(&r.ID)
	if err != nil {
		return Record{}, fmt.Errorf("storing the deployment: %w", err)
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
	q := "SELECT " + columns + " FROM deployments"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY at DESC, id DESC"
	if f.Limit > 0 {
		args = append(args, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	return p.query(ctx, q, args...)
}

func (p *Postgres) Current(ctx context.Context) ([]Record, error) {
	return p.query(ctx, `SELECT `+columns+` FROM (
		SELECT DISTINCT ON (environment, service) * FROM deployments
		WHERE status = 'success' ORDER BY environment, service, at DESC, id DESC
	) latest ORDER BY environment, service`)
}

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

func (p *Postgres) query(ctx context.Context, q string, args ...any) ([]Record, error) {
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("reading deployments: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Record, error) {
		var r Record
		d := &r.Deployment
		err := row.Scan(&r.ID, &r.At, &d.Environment, &d.Service, &d.ServiceType, &d.Status, &d.Outcome, &d.Duration,
			&d.Commit, &d.Author, &d.Message, &d.RunURL, &d.ImageTag, &d.RunID, &d.TriggeredBy, &r.WrittenBy)
		r.At = r.At.UTC()
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("reading deployments: %w", err)
	}
	return out, nil
}
