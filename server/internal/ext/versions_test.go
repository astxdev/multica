// Integration tests for skill and agent versions against a real Postgres with
// the repository migrations applied. Skipped when DATABASE_URL is unset.
package ext_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestResolveSkillPrefersPinThenLatest(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ws, skill, agent, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM ext_skill_version WHERE workspace_id = $1`, ws)
		_, _ = pool.Exec(ctx, `DELETE FROM ext_agent_skill_pin WHERE workspace_id = $1`, ws)
	})
	id := func(u uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: u, Valid: true} }
	v := &ext.Versions{DB: pool, Flags: flagService(ext.FlagVersions, true)}
	resolve := func(a uuid.UUID) *ext.SkillSnapshot {
		t.Helper()
		snap, err := v.ResolveSkill(ctx, id(a), id(skill))
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}

	if snap, err := v.ResolveSkill(ctx, id(agent), id(skill)); !errors.Is(err, ext.ErrSkillUnpublished) || snap != nil {
		t.Fatalf("a never-published skill must not be delivered, got %+v, %v", snap, err)
	}
	v1 := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO ext_skill_version (id, workspace_id, skill_id, version, description, content, files)
		VALUES ($1, $2, $3, 1, 'd', 'um', '[{"path":"a.md","content":"x"}]'), (gen_random_uuid(), $2, $3, 2, 'd', 'dois', '[]')`, v1, ws, skill); err != nil {
		t.Fatal(err)
	}
	if got := resolve(agent); got == nil || got.Content != "dois" {
		t.Fatalf("expected the latest version, got %+v", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ext_agent_skill_pin (agent_id, skill_id, workspace_id, version_id) VALUES ($1, $2, $3, $4)`, agent, skill, ws, v1); err != nil {
		t.Fatal(err)
	}
	if got := resolve(agent); got == nil || got.Content != "um" || len(got.Files) != 1 {
		t.Fatalf("expected the pinned version with its files, got %+v", got)
	}
	if got := resolve(other); got == nil || got.Content != "dois" {
		t.Fatalf("a pin must not affect other agents, got %+v", got)
	}
	off := &ext.Versions{DB: pool, Flags: flagService(ext.FlagVersions, false)}
	if snap, err := off.ResolveSkill(ctx, id(agent), id(skill)); err != nil || snap != nil {
		t.Fatalf("flag off must keep upstream behavior, got %+v, %v", snap, err)
	}
}

func TestRecordTaskBumpsVersionOnlyOnChange(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	ws, agentID := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM ext_agent_version WHERE workspace_id = $1`, ws)
		_, _ = pool.Exec(ctx, `DELETE FROM ext_task_agent_version WHERE workspace_id = $1`, ws)
	})
	v := &ext.Versions{DB: pool, Flags: flagService(ext.FlagVersions, true)}
	agent := db.Agent{ID: pgtype.UUID{Bytes: agentID, Valid: true}, WorkspaceID: pgtype.UUID{Bytes: ws, Valid: true}, Instructions: "a"}
	record := func(model string) int {
		t.Helper()
		task := uuid.New()
		if err := v.RecordTask(ctx, agent, "claude", model, pgtype.UUID{Bytes: task, Valid: true}); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT version FROM ext_task_agent_version WHERE task_id = $1`, task).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := record("sonnet"); got != 1 {
		t.Fatalf("first run: got v%d", got)
	}
	if got := record("sonnet"); got != 1 {
		t.Fatalf("unchanged agent: got v%d", got)
	}
	if got := record("opus"); got != 2 {
		t.Fatalf("model change: got v%d", got)
	}
	agent.Instructions = "b"
	if got := record("opus"); got != 3 {
		t.Fatalf("instructions change: got v%d", got)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM ext_agent_profile WHERE workspace_id = $1`, ws)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO ext_agent_profile (agent_id, workspace_id, output_schema) VALUES ($1, $2, '{"type":"object"}')`, agentID, ws); err != nil {
		t.Fatal(err)
	}
	if got := record("opus"); got != 4 {
		t.Fatalf("contract change: got v%d", got)
	}
}

// Skills that were already being delivered when RF-16 started to be enforced
// must keep reaching their agents, so the migration publishes them as v1.
func TestSkillBaselineMigrationPublishesExistingSkills(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	migration, err := os.ReadFile("../../migrations/9015_ext_skill_version_baseline.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ws, fresh, published := uuid.New(), uuid.New(), uuid.New()
	exec(`SET LOCAL session_replication_role = replica`)
	exec(`INSERT INTO skill (id, workspace_id, name, description, content) VALUES ($1, $3, 'antiga', 'd', 'corpo'), ($2, $3, 'publicada', 'd', 'rascunho')`, fresh, published, ws)
	exec(`INSERT INTO skill_file (skill_id, path, content) VALUES ($1, 'a.md', 'apoio')`, fresh)
	exec(`INSERT INTO ext_skill_version (workspace_id, skill_id, version, description, content, files) VALUES ($1, $2, 1, 'd', 'aprovado', '[]')`, ws, published)
	exec(string(migration))
	exec(string(migration)) // idempotent

	v := &ext.Versions{DB: tx, Flags: flagService(ext.FlagVersions, true)}
	id := func(u uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: u, Valid: true} }
	got, err := v.ResolveSkill(ctx, id(uuid.New()), id(fresh))
	if err != nil || got.Content != "corpo" || len(got.Files) != 1 || got.Files[0] != (ext.SkillFile{Path: "a.md", Content: "apoio"}) {
		t.Fatalf("existing skill was not published as is: %+v, %v", got, err)
	}
	got, err = v.ResolveSkill(ctx, id(uuid.New()), id(published))
	if err != nil || got.Content != "aprovado" {
		t.Fatalf("an already published skill must not be touched: %+v, %v", got, err)
	}
}
