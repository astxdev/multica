// FORK: a client's change request wakes the agent that made the art only when
// the auto adjust flag is on.
package main

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/ext"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

func TestClientChangeRequestWakesTheDesigner(t *testing.T) {
	if testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	bus := events.New()
	tasks := service.NewTaskService(db.New(testPool), testPool, nil, bus)
	ws, user := util.MustParseUUID(testWorkspaceID), util.MustParseUUID(testUserID)

	var agent pgtype.UUID
	if err := testPool.QueryRow(ctx, `SELECT id FROM agent WHERE workspace_id = $1 AND name = 'Integration Test Agent'`, ws).Scan(&agent); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := testPool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for name, on := range map[string]bool{"flag on": true, "flag off": false} {
		t.Run(name, func(t *testing.T) {
			issue := pgtype.UUID{Bytes: uuid.New(), Valid: true}
			comment := pgtype.UUID{Bytes: uuid.New(), Valid: true}
			number := int(uuid.New().ID()%900000) + 100000
			exec(`INSERT INTO issue (id, workspace_id, title, status, creator_type, creator_id, number) VALUES ($1, $2, 'post', 'in_review', 'member', $3, $4)`, issue, ws, user, number)
			t.Cleanup(func() {
				for _, sql := range []string{`DELETE FROM agent_task_queue WHERE issue_id = $1`, `DELETE FROM attachment WHERE issue_id = $1`, `DELETE FROM comment WHERE issue_id = $1`, `DELETE FROM issue WHERE id = $1`} {
					_, _ = testPool.Exec(ctx, sql, issue)
				}
			})
			exec(`INSERT INTO comment (id, workspace_id, issue_id, author_type, author_id, content) VALUES ($1, $2, $3, 'agent', $4, 'arte')`, comment, ws, issue, agent)
			exec(`INSERT INTO attachment (workspace_id, issue_id, comment_id, uploader_type, uploader_id, filename, url, content_type, size_bytes) VALUES ($1, $2, $3, 'agent', $4, 'a.png', 'http://x/a.png', 'image/png', 1)`, ws, issue, comment, agent)

			flags := featureflag.NewStaticProvider()
			flags.Set(ext.FlagClientAutoAdjust, featureflag.Rule{Default: on})
			var applied ext.ClientAnswer
			decide := commentClientDecision(testPool, bus, tasks, featureflag.NewService(flags), func(_ context.Context, _, _ pgtype.UUID, answer ext.ClientAnswer) error {
				applied = answer
				return nil
			})
			if err := decide(ctx, ext.ClientDecision{WorkspaceID: ws, IssueID: issue, RequestedBy: user, ContactName: "Ana", Feedback: "troque a foto", Answer: ext.AnswerChanges}); err != nil {
				t.Fatal(err)
			}

			var content string
			var queued int
			if err := testPool.QueryRow(ctx, `SELECT content, (SELECT count(*) FROM agent_task_queue q WHERE q.trigger_comment_id = c.id AND q.agent_id = $2)
				FROM comment c WHERE c.issue_id = $1 AND c.author_type = 'member'`, issue, agent).Scan(&content, &queued); err != nil {
				t.Fatal(err)
			}
			want := 0
			if on {
				want = 1
			}
			if queued != want || strings.Contains(content, "mention://agent/") != on || !strings.Contains(content, "> troque a foto") || applied != ext.AnswerChanges {
				t.Fatalf("queued %d, applied %q, comment %q", queued, applied, content)
			}
		})
	}
}

func TestClientChangeRequestSaysWhenTheAgentCannotStart(t *testing.T) {
	if testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	bus := events.New()
	tasks := service.NewTaskService(db.New(testPool), testPool, nil, bus)
	ws, user := util.MustParseUUID(testWorkspaceID), util.MustParseUUID(testUserID)
	agent := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	issue := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	comment := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	t.Cleanup(func() {
		for _, sql := range []string{`DELETE FROM attachment WHERE issue_id = $1`, `DELETE FROM comment WHERE issue_id = $1`, `DELETE FROM issue WHERE id = $1`} {
			_, _ = testPool.Exec(ctx, sql, issue)
		}
		_, _ = testPool.Exec(ctx, `DELETE FROM agent WHERE id = $1`, agent)
	})
	for _, q := range []struct {
		sql  string
		args []any
	}{
		// An agent that was never given a runtime.
		{`INSERT INTO agent (id, workspace_id, name, runtime_mode) VALUES ($1, $2, 'agent without runtime', 'local')`, []any{agent, ws}},
		{`INSERT INTO issue (id, workspace_id, title, status, creator_type, creator_id, number) VALUES ($1, $2, 'post', 'in_review', 'member', $3, $4)`, []any{issue, ws, user, int(uuid.New().ID()%900000) + 100000}},
		{`INSERT INTO comment (id, workspace_id, issue_id, author_type, author_id, content) VALUES ($1, $2, $3, 'agent', $4, 'arte')`, []any{comment, ws, issue, agent}},
		{`INSERT INTO attachment (workspace_id, issue_id, comment_id, uploader_type, uploader_id, filename, url, content_type, size_bytes) VALUES ($1, $2, $3, 'agent', $4, 'a.png', 'http://x/a.png', 'image/png', 1)`, []any{ws, issue, comment, agent}},
	} {
		if _, err := testPool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	flags := featureflag.NewStaticProvider()
	flags.Set(ext.FlagClientAutoAdjust, featureflag.Rule{Default: true})
	decide := commentClientDecision(testPool, bus, tasks, featureflag.NewService(flags), func(context.Context, pgtype.UUID, pgtype.UUID, ext.ClientAnswer) error { return nil })
	if err := decide(ctx, ext.ClientDecision{WorkspaceID: ws, IssueID: issue, RequestedBy: user, ContactName: "Ana", Feedback: "x", Answer: ext.AnswerChanges}); err == nil {
		t.Fatal("expected the failed start to be reported")
	}
	var warned int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM comment WHERE issue_id = $1 AND content LIKE '%Não consegui acionar%'`, issue).Scan(&warned); err != nil || warned != 1 {
		t.Fatalf("the issue must say the agent did not start: %d, %v", warned, err)
	}
}
