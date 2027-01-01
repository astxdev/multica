// Tests for the send_approval node, against a real Postgres (skipped without
// DATABASE_URL).
package ext

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func sendGraph(value string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "resumo", Type: NodeAgent, AgentID: uuid.NewString(), Prompt: "Planeje"},
			{ID: "enviar", Type: NodeSendApproval, Field: "resumo", Value: value},
			{ID: "fim", Type: NodeOutput},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "resumo"}, {Source: "resumo", Target: "enviar"}, {Source: "enviar", Target: "fim"}},
	}
}

func TestSendApprovalValidate(t *testing.T) {
	for _, value := range []string{"", "0", "90"} {
		if err := sendGraph(value).Validate(); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
	for _, value := range []string{"-1", "abc", "1441"} {
		if sendGraph(value).Validate() == nil {
			t.Errorf("%q: expected an error", value)
		}
	}
	g := sendGraph("")
	g.Nodes[2].Field = "inicio"
	if g.Validate() == nil {
		t.Error("a source that is not an agent step must fail")
	}
}

type sendHarness struct {
	*socialHarness
	project uuid.UUID
	now     time.Time
	fail    bool
	sent    []map[string]string
	hermes  *Hermes
	art     *ArtSync
}

// newSendHarness is a run parked on "enviar", on a Monday at noon.
func newSendHarness(t *testing.T) *sendHarness {
	t.Helper()
	s := &sendHarness{socialHarness: newSocialHarness(t, "IG1"), project: uuid.New()}
	ctx := context.Background()
	s.hermes = fakeHermes(t, &s.fail, &s.sent)
	s.now = time.Now().In(saoPaulo).Add(24 * time.Hour)
	for s.now.Weekday() != time.Monday {
		s.now = s.now.Add(24 * time.Hour)
	}
	s.now = time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 12, 0, 0, 0, saoPaulo)
	// The harness parks on the publish node; the run is moved to the send one.
	raw, _ := json.Marshal(sendGraph(""))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE ext_flow_version SET graph = $2 WHERE workspace_id = $1`, []any{s.ws, raw}},
		{`DELETE FROM ext_flow_node_run WHERE workspace_id = $1 AND node_id = 'publicar'`, []any{s.ws}},
	} {
		if _, err := s.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	s.seedRows(`INSERT INTO project_resource (workspace_id, project_id, resource_type, resource_ref) VALUES ($1, $2, 'contact', '{"name":"Ana Souza","phone":"5511999999999"}')`, s.ws, s.project)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})
	return s
}

// post is a ready post of the client; parent decides whether this run made it.
func (s *sendHarness) post(title, status string, publishAt time.Time, ownRun bool) pgtype.UUID {
	s.t.Helper()
	issue := s.child(title, status, postBlock(publishAt, ""))
	s.attach(issue, "image/jpeg")
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, s.project)
	if !ownRun {
		s.seedRows(`UPDATE issue SET parent_issue_id = NULL WHERE id = $1`, issue)
	}
	return issue
}

func (s *sendHarness) tick(at time.Time) {
	s.t.Helper()
	e := s.engine()
	e.Hermes = s.hermes
	e.Art = s.art
	e.Now = func() time.Time { return at }
	if err := e.Advance(context.Background(), s.run); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sendHarness) linked(issue pgtype.UUID) bool {
	var ok bool
	if err := s.pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM ext_client_approval WHERE issue_id = $1 AND status = 'pending' AND sent_at IS NOT NULL)`, issue).Scan(&ok); err != nil {
		s.t.Fatal(err)
	}
	return ok
}

func TestSendApprovalGroupsEverythingInOneLink(t *testing.T) {
	s := newSendHarness(t)
	future := s.now.Add(10 * 24 * time.Hour)
	own := s.post("meu", "in_review", future, true)
	leftover := s.post("de outro fluxo", "in_review", future, false)
	stale := s.post("esquecido", "in_review", s.now.Add(-48*time.Hour), false)
	internal := s.post("ainda interno", "in_review_internal", future, false)

	s.tick(s.now)
	s.tick(s.now.Add(29 * time.Minute))
	if len(s.sent) != 0 {
		t.Fatalf("must hold for the window: %+v", s.sent)
	}
	s.tick(s.now.Add(31 * time.Minute))
	if len(s.sent) != 1 || !strings.Contains(s.sent[0]["message"], "2 posts") {
		t.Fatalf("one message for both posts: %+v", s.sent)
	}
	if !s.linked(own) || !s.linked(leftover) || s.linked(stale) || s.linked(internal) {
		t.Fatal("wrong posts in the link")
	}
	s.tick(s.now.Add(32 * time.Minute)) // the output node
	if run, msg := s.runStatus(); run != "completed" {
		t.Fatalf("run: %s %s", run, msg)
	}
}

func TestSendApprovalWaitsForBusinessHours(t *testing.T) {
	s := newSendHarness(t)
	s.post("meu", "in_review", s.now.Add(10*24*time.Hour), true)
	night := s.now.Add(10 * time.Hour) // Monday 22h
	s.tick(night)
	s.tick(night.Add(time.Hour))
	if len(s.sent) != 0 {
		t.Fatalf("sent at night: %+v", s.sent)
	}
	s.tick(s.now.Add(21 * time.Hour)) // Tuesday 9h
	if len(s.sent) != 1 {
		t.Fatalf("not sent in the morning: %+v", s.sent)
	}
}

func TestSendApprovalSkipsWhatWasAlreadySent(t *testing.T) {
	s := newSendHarness(t)
	issue := s.post("meu", "in_review", s.now.Add(10*24*time.Hour), true)
	content, _, err := postReadiness(context.Background(), s.pool, s.ws, issue, postBlock(s.now.Add(10*24*time.Hour), ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := insertBatchLink(context.Background(), s.pool, batchLink{ws: s.ws, project: pgtype.UUID{Bytes: s.project, Valid: true}, user: s.ws, name: "Ana", phone: "1", posts: []linkPost{{issue: issue, hash: content.hash()}}}); err != nil {
		t.Fatal(err)
	}
	s.tick(s.now)
	s.tick(s.now) // the output node
	if run, msg := s.runStatus(); run != "completed" || len(s.sent) != 0 {
		t.Fatalf("run: %s %s, %d messages", run, msg, len(s.sent))
	}
}

func TestSendApprovalFailureCanBeSentAgain(t *testing.T) {
	s := newSendHarness(t)
	issue := s.post("meu", "in_review", s.now.Add(10*24*time.Hour), true)
	s.fail = true
	s.tick(s.now)
	s.tick(s.now.Add(time.Hour))
	if run, msg := s.runStatus(); run != "failed" || !strings.Contains(msg, "WhatsApp") || s.linked(issue) {
		t.Fatalf("run: %s %s", run, msg)
	}
	var sent, answered bool
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	content, _, err := postReadiness(ctx, tx, s.ws, issue, postBlock(s.now.Add(10*24*time.Hour), ""))
	if err != nil {
		t.Fatal(err)
	}
	if sent, answered, err = linkState(ctx, tx, s.ws, issue, content.hash()); err != nil || sent || answered {
		t.Fatalf("a failed send must count as not sent: %v %v %v", sent, answered, err)
	}
}

func TestSendApprovalNeedsAContact(t *testing.T) {
	s := newSendHarness(t)
	s.post("meu", "in_review", s.now.Add(10*24*time.Hour), true)
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws); err != nil {
		t.Fatal(err)
	}
	s.tick(s.now)
	if run, msg := s.runStatus(); run != "failed" || !strings.Contains(msg, "contato") {
		t.Fatalf("run: %s %s", run, msg)
	}
}

func TestSendApprovalNeverSendsWhatIsNotInExternalReview(t *testing.T) {
	s := newSendHarness(t)
	future := s.now.Add(10 * 24 * time.Hour)
	first := s.post("pronto", "in_review", future, true)
	late := s.post("interno", "in_review_internal", future, true)

	s.tick(s.now)
	s.tick(s.now.Add(31 * time.Minute))
	if len(s.sent) != 1 || !s.linked(first) || s.linked(late) {
		t.Fatalf("only the post in external review goes: %+v", s.sent)
	}
	var status string
	if err := s.pool.QueryRow(context.Background(), `SELECT status FROM issue WHERE id = $1`, late).Scan(&status); err != nil || status != "in_review_internal" {
		t.Fatalf("the node must not move posts: %q, %v", status, err)
	}
	s.tick(s.now.Add(2 * time.Hour))
	if run, msg := s.runStatus(); run != "running" || len(s.sent) != 1 {
		t.Fatalf("must wait for the other post: %s %s, %d messages", run, msg, len(s.sent))
	}

	s.seedRows(`UPDATE issue SET status = 'in_review' WHERE id = $1`, late)
	s.tick(s.now.Add(3 * time.Hour))
	s.tick(s.now.Add(3*time.Hour + 31*time.Minute))
	s.tick(s.now.Add(3*time.Hour + 32*time.Minute)) // the output node
	if run, msg := s.runStatus(); run != "completed" || len(s.sent) != 2 || !s.linked(late) {
		t.Fatalf("second link: %s %s, %d messages", run, msg, len(s.sent))
	}
}
