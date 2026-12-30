// Tests for publish_social queuing each post as soon as the client approves it,
// instead of holding the whole batch until the last one is settled.
package ext

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// post creates a finished sub-issue with art, ready for the client.
func (s *socialHarness) post(title, status string, when time.Time) pgtype.UUID {
	s.t.Helper()
	issue := s.child(title, status, postBlock(when, ""))
	s.attach(issue, "image/jpeg")
	return issue
}

func (s *socialHarness) approve(issue pgtype.UUID) {
	s.t.Helper()
	var decisions []ClientDecision
	token, hash := s.link(issue)
	if w := s.call(http.MethodPost, token, url.Values{"decision": {"approve"}, "content": {hash}}, &decisions); w.Code != http.StatusOK {
		s.t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
}

func (s *socialHarness) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *socialHarness) queuedFor(issue pgtype.UUID) int {
	s.t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM ext_social_post WHERE issue_id = $1`, issue).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func TestPublishSocialQueuesEachPostOnceApproved(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	future := time.Now().Add(48 * time.Hour)
	first := s.post("aprovado primeiro", "in_review", future)
	waiting := s.post("aguardando o cliente", "in_review", future)
	reworked := s.post("em ajuste", "blocked", future)
	s.child("descartado", "cancelled", "sem bloco nenhum")

	s.approve(first)
	if status := s.publishWithApproval(); status != "running" || s.queuedFor(first) != 2 || s.queued() != 2 {
		t.Fatalf("only the approved post must be queued while the rest waits: %s, %d queued", status, s.queued())
	}

	// A queued post is settled for this node: its time going by, or its issue
	// being published, must not fail the run while the others are open.
	s.exec(`UPDATE issue SET description = $2 WHERE id = $1`, first, postBlock(time.Now().Add(-48*time.Hour), ""))
	if status := s.publishWithApproval(); status != "running" || s.queued() != 2 {
		_, msg := s.runStatus()
		t.Fatalf("a queued post must not be checked again: %s %q", status, msg)
	}

	s.approve(waiting)
	if status := s.publishWithApproval(); status != "running" || s.queued() != 4 {
		t.Fatalf("second approval: %s, %d queued", status, s.queued())
	}

	// Approved content of a post that went back to work is not queued yet.
	s.approve(reworked)
	if status := s.publishWithApproval(); status != "running" || s.queuedFor(reworked) != 0 {
		t.Fatalf("a blocked post must wait: %s, %d queued", status, s.queuedFor(reworked))
	}
	s.exec(`UPDATE issue SET status = 'done' WHERE id = $1`, reworked)
	if status := s.publishWithApproval(); status != "completed" || s.queued() != 6 {
		_, msg := s.runStatus()
		t.Fatalf("all settled: %s %q, %d queued", status, msg, s.queued())
	}
	var total, posts int
	if err := s.pool.QueryRow(context.Background(), `SELECT (output->>'enfileirados')::int, jsonb_array_length(output->'posts') FROM ext_flow_node_run WHERE run_id = $1 AND node_id = 'publicar'`, s.run).Scan(&total, &posts); err != nil || total != 6 || posts != 3 {
		t.Fatalf("the output must cover every pass: %d rows, %d posts, %v", total, posts, err)
	}
}

func TestPublishSocialQueuesApprovedPostsBeforeFailingOnABrokenOne(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ok := s.post("aprovado", "in_review", time.Now().Add(48*time.Hour))
	broken := s.child("post quebrado", "in_progress", "só texto")
	s.approve(ok)
	late := s.post("aprovado na mesma passada", "in_progress", time.Now().Add(48*time.Hour))

	if status := s.publishWithApproval(); status != "running" || s.queuedFor(ok) != 2 {
		t.Fatalf("a post still being worked on must not block the approved one: %s, %d queued", status, s.queued())
	}
	s.approve(late)
	s.exec(`UPDATE issue SET status = 'in_review' WHERE id = ANY($1)`, []pgtype.UUID{broken, late})
	status := s.publishWithApproval()
	_, msg := s.runStatus()
	if status != "failed" || !strings.Contains(msg, "post quebrado") || strings.Contains(msg, `"aprovado"`) || s.queuedFor(late) != 2 || s.queued() != 4 {
		t.Fatalf("status %q, message %q, %d queued", status, msg, s.queued())
	}
}
