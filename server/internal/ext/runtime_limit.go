// Per-runtime parallelism limit (RF-06). The upstream already caps tasks per
// agent and per daemon process; this adds a cap per runtime, editable at
// runtime and enforced server-side inside the upstream claim transaction.
package ext

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// ErrRuntimeAtCapacity tells the caller to roll back the claim transaction so
// the task stays queued.
var ErrRuntimeAtCapacity = errors.New("runtime is at its parallel task limit")

// RuntimeLimiter enforces ext_runtime_limit during task claims.
type RuntimeLimiter struct {
	Flags *featureflag.Service
}

// Check must be called in the same transaction that just moved task to
// 'dispatched'. It returns ErrRuntimeAtCapacity when that claim pushed the
// runtime over its limit.
//
// The advisory lock serializes concurrent claims for the same runtime until
// commit/rollback, so the count below sees every competing claim that won.
func (l *RuntimeLimiter) Check(ctx context.Context, qtx *db.Queries, task db.AgentTaskQueue) error {
	if l == nil || !enabled(ctx, l.Flags, FlagRuntimeLimits) || !task.RuntimeID.Valid {
		return nil
	}
	conn := qtx.ExtDB()

	var limit int64
	err := conn.QueryRow(ctx,
		`SELECT max_parallel FROM ext_runtime_limit WHERE runtime_id = $1`, task.RuntimeID,
	).Scan(&limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load runtime limit: %w", err)
	}

	if _, err := conn.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended('ext_runtime_limit:' || $1::uuid::text, 0))`, task.RuntimeID,
	); err != nil {
		return fmt.Errorf("lock runtime limit: %w", err)
	}

	// Same statuses the upstream counts as capacity-bearing in CountRunningTasks.
	var active int64
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FROM agent_task_queue
		WHERE runtime_id = $1 AND status IN ('dispatched', 'running', 'waiting_local_directory')`,
		task.RuntimeID,
	).Scan(&active); err != nil {
		return fmt.Errorf("count runtime tasks: %w", err)
	}
	if active > limit {
		return ErrRuntimeAtCapacity
	}
	return nil
}
