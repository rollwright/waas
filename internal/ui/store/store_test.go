package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rollwright/waas/internal/metrics"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func rec(env, svc, status string, ago time.Duration) Record {
	return Record{At: t0.Add(-ago), WrittenBy: "key:ci", Delivery: metrics.Delivery{
		Environment: env, Service: svc, Status: status, ServiceType: "dotnet", Outcome: "built",
		Duration: 90, Commit: "abcdef0", Author: "dev", Message: "Fix", RunURL: "https://ci/run/1",
		ImageTag: "build-1-sha-abcdef0", RunID: "1", TriggeredBy: "dev"}}
}

// contract is what every Store does.
func contract(t *testing.T, s Store) {
	ctx := context.Background()
	require.NoError(t, s.Ping(ctx))
	for _, r := range []Record{
		rec("staging", "api", "success", 3*time.Hour),
		rec("staging", "api", "failure", 2*time.Hour),
		rec("staging", "web", "success", time.Hour),
		rec("production", "api", "success", 30*time.Minute),
	} {
		got, err := s.Add(ctx, r)
		require.NoError(t, err)
		assert.NotZero(t, got.ID)
	}

	all, err := s.List(ctx, Filter{})
	require.NoError(t, err)
	require.Len(t, all, 4)
	assert.Equal(t, "production", all[0].Environment, "newest first")
	got := all[0]
	got.ID = 0
	assert.Equal(t, rec("production", "api", "success", 30*time.Minute), got, "every field kept")

	for name, tc := range map[string]struct {
		f    Filter
		want int
	}{
		"environment":  {Filter{Environment: "staging"}, 3},
		"service":      {Filter{Service: "api"}, 3},
		"status":       {Filter{Status: "failure"}, 1},
		"since":        {Filter{Since: t0.Add(-90 * time.Minute)}, 2},
		"limit":        {Filter{Limit: 2}, 2},
		"offset":       {Filter{Offset: 3}, 1},
		"a page":       {Filter{Limit: 2, Offset: 1}, 2},
		"past the end": {Filter{Offset: 9}, 0},
		"all of them":  {Filter{Environment: "staging", Service: "api", Status: "success"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := s.List(ctx, tc.f)
			require.NoError(t, err)
			assert.Len(t, got, tc.want)
		})
	}

	// A page starts where the one before it ended.
	page, err := s.List(ctx, Filter{Limit: 2, Offset: 2})
	require.NoError(t, err)
	assert.Equal(t, all[2:], page)

	// The failure after staging's api success doesn't replace it.
	cur, err := s.Current(ctx)
	require.NoError(t, err)
	var places []string
	for _, r := range cur {
		places = append(places, r.Environment+"/"+r.Service+"@"+r.At.Format("15:04"))
	}
	assert.Equal(t, []string{"production/api@09:30", "staging/api@07:00", "staging/web@09:00"}, places)
}

func TestMemory(t *testing.T) { contract(t, &Memory{}) }

// TestPostgres runs against the database at $WAAS_UI_TEST_DATABASE_URL,
// dropping its deliveries table first; CI sets it.
func TestPostgres(t *testing.T) {
	url := os.Getenv("WAAS_UI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("WAAS_UI_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	require.NoError(t, err)
	_, err = p.pool.Exec(ctx, "DROP TABLE deliveries")
	require.NoError(t, err)
	p.Close()

	p, err = Open(ctx, url)
	require.NoError(t, err)
	defer p.Close()
	contract(t, p)

	// Opening again keeps what's there.
	again, err := Open(ctx, url)
	require.NoError(t, err)
	defer again.Close()
	all, err := again.List(ctx, Filter{})
	require.NoError(t, err)
	assert.Len(t, all, 4)
}

func TestOpen_Unreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := Open(ctx, "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	assert.ErrorContains(t, err, "creating the deliveries table")
}
