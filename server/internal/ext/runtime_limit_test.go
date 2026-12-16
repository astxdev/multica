// Integration tests for the per-runtime limit against a real Postgres with
// the repository migrations applied. Skipped when DATABASE_URL is unset.
package ext_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/ext"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func flagService(key string, on bool) *featureflag.Service {
	p := featureflag.NewStaticProvider()
	p.Set(key, featureflag.Rule{Default: on})
	return featureflag.NewService(p)
}

// claimAll races n claims against one runtime and returns how many committed.
func claimAll(t *testing.T, pool *pgxpool.Pool, lim *ext.RuntimeLimiter, limit, n int) int {
	t.Helper()
	ctx := context.Background()
	runtimeID := uuid.New()

	// Foreign keys on agent_task_queue are irrelevant here; use a private
	// table-shaped fixture by disabling triggers for the seeding session.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`SET session_replication_role = replica`)
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.New()
		exec(`INSERT INTO agent_task_queue (id, agent_id, runtime_id, status) VALUES ($1, $2, $3, 'queued')`, ids[i], uuid.New(), runtimeID)
	}
	exec(`SET session_replication_role = DEFAULT`)
	exec(`INSERT INTO ext_runtime_limit (runtime_id, workspace_id, max_parallel) VALUES ($1, $2, $3)`, runtimeID, uuid.New(), limit)
	conn.Release()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM agent_task_queue WHERE runtime_id = $1`, runtimeID)
		_, _ = pool.Exec(ctx, `DELETE FROM ext_runtime_limit WHERE runtime_id = $1`, runtimeID)
	})

	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	start := make(chan struct{})
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `UPDATE agent_task_queue SET status = 'dispatched' WHERE id = $1`, id); err != nil {
				t.Error(err)
				return
			}
			err = lim.Check(ctx, db.New(tx), db.AgentTaskQueue{RuntimeID: pgtype.UUID{Bytes: runtimeID, Valid: true}})
			if errors.Is(err, ext.ErrRuntimeAtCapacity) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			if err := tx.Commit(ctx); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			won++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()
	return won
}

func TestRuntimeLimitHoldsUnderConcurrentClaims(t *testing.T) {
	pool := testPool(t)
	lim := &ext.RuntimeLimiter{Flags: flagService(ext.FlagRuntimeLimits, true)}
	for round := 0; round < 20; round++ {
		if got := claimAll(t, pool, lim, 3, 10); got != 3 {
			t.Fatalf("round %d: %d claims committed, want exactly 3", round, got)
		}
	}
}

func TestRuntimeLimitIgnoredWhenFlagOff(t *testing.T) {
	pool := testPool(t)
	lim := &ext.RuntimeLimiter{Flags: flagService(ext.FlagRuntimeLimits, false)}
	if got := claimAll(t, pool, lim, 3, 10); got != 10 {
		t.Fatalf("%d claims committed, want all 10 with the flag off", got)
	}
}
