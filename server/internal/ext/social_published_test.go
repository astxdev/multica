// Tests of the art selection, the connection's project and the move to
// "published". They need DATABASE_URL.
package ext

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestIssueImagesTakesTheLatestDelivery(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	issue := s.child("post", "in_review", "")
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM comment WHERE workspace_id = $1`, s.ws) })

	start := time.Now().Add(-time.Hour)
	image := func(comment *uuid.UUID, minute int) string {
		id := uuid.New()
		s.seedRows(`INSERT INTO attachment (id, workspace_id, issue_id, comment_id, uploader_type, uploader_id, filename, url, content_type, size_bytes, created_at) VALUES ($1, $2, $3, $4, 'agent', $5, 'a.jpg', 'http://x/a.jpg', 'image/jpeg', 10, $6)`,
			id, s.ws, issue, comment, uuid.New(), start.Add(time.Duration(minute)*time.Minute))
		return id.String()
	}
	comment := func(author string, minute int) *uuid.UUID {
		id := uuid.New()
		s.seedRows(`INSERT INTO comment (id, workspace_id, issue_id, author_type, author_id, content, type, created_at) VALUES ($1, $2, $3, $4, $5, 'x', 'comment', $6)`,
			id, s.ws, issue, author, uuid.New(), start.Add(time.Duration(minute)*time.Minute))
		return &id
	}
	want := func(step string, ids ...string) {
		t.Helper()
		got, err := issueImages(ctx, s.pool, s.ws, issue)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(ids) {
			t.Fatalf("%s: got %+v, want %v", step, got, ids)
		}
		for i, id := range ids {
			if got[i].AttachmentID != id {
				t.Fatalf("%s: got %+v, want %v", step, got, ids)
			}
		}
	}

	briefing := image(nil, 1)
	want("only what is on the issue", briefing)
	first := image(comment("agent", 2), 2)
	want("the delivery replaces the briefing print", first)
	image(comment("member", 3), 3)
	want("a person's print never enters", first)
	second := image(comment("agent", 4), 4)
	want("a newer version replaces the old one", second)
	manual := image(nil, 5)
	want("art attached afterwards wins", manual)
}

func TestConnectionBelongsToOneProject(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	issue := s.child("post", "done", "")
	project, other := uuid.New(), uuid.New()
	check := func() string {
		t.Helper()
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		problem, err := checkConnectionProject(ctx, tx, s.ws, s.conn, []childIssue{{ID: issue, Status: "done"}})
		if err != nil {
			t.Fatal(err)
		}
		return problem
	}
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project)
	if check() != "" {
		t.Fatal("an untied connection serves any project without its own")
	}
	s.seedRows(`UPDATE ext_social_connection SET project_id = $2 WHERE id = $1`, s.conn, other)
	if check() == "" {
		t.Fatal("another client's connection must be refused")
	}
	s.seedRows(`UPDATE ext_social_connection SET project_id = $2 WHERE id = $1`, s.conn, project)
	if check() != "" {
		t.Fatal("the project's own connection must pass")
	}
	s.seedRows(`UPDATE ext_social_connection SET project_id = NULL WHERE id = $1`, s.conn)
	s.seedRows(`INSERT INTO ext_social_connection (workspace_id, name, page_id, token_enc, created_by, project_id) VALUES ($1, 'Dono', 'P2', '\x00', $2, $3)`, s.ws, uuid.New(), project)
	if check() == "" {
		t.Fatal("a project with its own connection cannot use an untied one")
	}
}

func TestMarkPublishedWaitsForEveryPost(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	issue := s.child("post", "done", "")
	post := func(platform, status string, at time.Time) {
		s.seedRows(`INSERT INTO ext_social_post (workspace_id, connection_id, run_id, issue_id, platform, caption, scheduled_for, status) VALUES ($1, $2, $3, $4, $5, 'c', $6, $7)`,
			s.ws, s.conn, s.run, issue, platform, at, status)
	}
	var marked []pgtype.UUID
	p := &SocialPublisher{Pool: s.pool, OnPublished: func(_ context.Context, _, id pgtype.UUID) error {
		if id == issue {
			marked = append(marked, id)
		}
		return nil
	}}
	run := func() {
		t.Helper()
		if err := p.markPublished(ctx); err != nil {
			t.Fatal(err)
		}
	}
	post("instagram", "published", time.Now())
	post("facebook", "scheduled", time.Now().Add(time.Hour))
	run()
	if len(marked) != 0 {
		t.Fatal("a post still scheduled must hold the issue")
	}
	s.seedRows(`UPDATE ext_social_post SET scheduled_for = now() - interval '1 minute' WHERE issue_id = $1`, issue)
	run()
	run()
	if len(marked) != 1 {
		t.Fatalf("reported %d times", len(marked))
	}
}
