// Tests for the publish_social node and the social publisher, against a real
// Postgres (skipped without DATABASE_URL) and a fake Meta server.
package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func publishGraph(conn string) FlowGraph {
	return FlowGraph{
		Nodes: []FlowNode{
			{ID: "inicio", Type: NodeTrigger},
			{ID: "resumo", Type: NodeAgent, AgentID: uuid.NewString(), Prompt: "Planeje"},
			{ID: "publicar", Type: NodeAgentPublishPlaceholder(), Field: "resumo", Value: conn},
			{ID: "fim", Type: NodeOutput},
		},
		Edges: []FlowEdge{{Source: "inicio", Target: "resumo"}, {Source: "resumo", Target: "publicar"}, {Source: "publicar", Target: "fim"}},
	}
}

// NodeAgentPublishPlaceholder keeps the graph literal above readable.
func NodeAgentPublishPlaceholder() string { return NodePublishSocial }

func TestPublishSocialValidate(t *testing.T) {
	conn := uuid.NewString()
	if err := publishGraph(conn).Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*FlowGraph){
		"sem conexão":      func(g *FlowGraph) { g.Nodes[2].Value = "" },
		"conexão inválida": func(g *FlowGraph) { g.Nodes[2].Value = "abc" },
		"sem passo":        func(g *FlowGraph) { g.Nodes[2].Field = "" },
		"passo não agente": func(g *FlowGraph) { g.Nodes[2].Field = "inicio" },
	}
	for name, mutate := range cases {
		g := publishGraph(conn)
		mutate(&g)
		if g.Validate() == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

// socialHarness is a run parked on a publish_social node whose source step finished.
type socialHarness struct {
	*flowHarness
	conn, parent pgtype.UUID
	issues       int
}

func newSocialHarness(t *testing.T, igUser string) *socialHarness {
	t.Helper()
	h := newFlowHarness(t)
	ctx := context.Background()
	s := &socialHarness{flowHarness: h, conn: pgtype.UUID{Bytes: uuid.New(), Valid: true}, issues: 2000}
	raw, _ := json.Marshal(publishGraph(uuid.UUID(s.conn.Bytes).String()))
	if _, err := h.pool.Exec(ctx, `UPDATE ext_flow_version SET graph = $2 WHERE workspace_id = $1`, h.ws, raw); err != nil {
		t.Fatal(err)
	}
	h.seedRows(`INSERT INTO ext_social_connection (id, workspace_id, name, page_id, ig_user_id, token_enc, created_by) VALUES ($1, $2, 'Cliente X', 'PAGE', $3, '\x00', $4)`, s.conn, h.ws, igUser, uuid.New())
	t.Cleanup(func() {
		for _, table := range []string{"ext_social_connection", "ext_social_post"} {
			_, _ = h.pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
		}
		_, _ = h.pool.Exec(ctx, `DELETE FROM attachment WHERE workspace_id = $1`, h.ws)
		_, _ = h.pool.Exec(ctx, `DELETE FROM issue WHERE workspace_id = $1`, h.ws)
	})
	h.outcome = TaskOutcome{Status: "completed", Output: `{"ok":true}`}
	h.step(3) // trigger, start the agent, agent completes: parked on publicar
	s.parent = h.stepIssue()
	return s
}

func (s *socialHarness) child(title, status, description string) pgtype.UUID {
	s.t.Helper()
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	s.issues++
	s.seedRows(`INSERT INTO issue (id, workspace_id, title, status, description, creator_type, creator_id, parent_issue_id, number) VALUES ($1, $2, $3, $4, $5, 'member', $6, $7, $8)`,
		id, s.ws, title, status, description, uuid.New(), s.parent, s.issues)
	return id
}

func (s *socialHarness) attach(issue pgtype.UUID, contentType string) {
	s.t.Helper()
	s.seedRows(`INSERT INTO attachment (workspace_id, issue_id, uploader_type, uploader_id, filename, url, content_type, size_bytes) VALUES ($1, $2, 'agent', $3, 'arte.jpg', 'http://x/arte.jpg', $4, 10)`,
		s.ws, issue, uuid.New(), contentType)
}

func (s *socialHarness) runStatus() (status, errMsg string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), `SELECT status, error FROM ext_flow_run WHERE id = $1`, s.run).Scan(&status, &errMsg); err != nil {
		s.t.Fatal(err)
	}
	return
}

func (s *socialHarness) queued() int {
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM ext_social_post WHERE workspace_id = $1`, s.ws).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func postBlock(when time.Time, extra string) string {
	return fmt.Sprintf("Brief...\n```json\n{\"legenda\":\"Olá\",\"publicar_em\":%q%s}\n```", when.Format(time.RFC3339), extra)
}

func TestPublishSocialQueuesApprovedPosts(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	future := time.Now().Add(48 * time.Hour)

	open := s.child("post aberto", "in_progress", postBlock(future, ""))
	if _, node := s.step(2); node != "publicar" || s.queued() != 0 {
		t.Fatalf("must wait while a sub-issue is open: at %q, %d queued", node, s.queued())
	}
	if _, err := s.pool.Exec(context.Background(), `UPDATE issue SET status = 'in_review_internal' WHERE id = $1`, open); err != nil {
		t.Fatal(err)
	}
	s.attach(open, "image/jpeg")
	s.attach(open, "application/pdf") // not an image: ignored
	fbOnly := s.child("só facebook", "in_review", postBlock(future, `,"plataformas":["facebook"]`))
	s.child("rejeitado", "cancelled", "sem bloco nenhum") // cancelled issues are never read

	status, _ := s.step(2)
	if status != "completed" {
		_, msg := s.runStatus()
		t.Fatalf("run status %q: %s", status, msg)
	}
	// "post aberto" goes to both platforms, "só facebook" to one.
	if s.queued() != 3 {
		t.Fatalf("expected 3 queued posts, got %d", s.queued())
	}
	var media string
	if err := s.pool.QueryRow(context.Background(), `SELECT media::text FROM ext_social_post WHERE issue_id = $1 AND platform = 'instagram'`, open).Scan(&media); err != nil || strings.Count(media, "attachment_id") != 1 {
		t.Fatalf("expected the jpeg attachment only: %q, %v", media, err)
	}
	var fbMedia string
	if err := s.pool.QueryRow(context.Background(), `SELECT media::text FROM ext_social_post WHERE issue_id = $1`, fbOnly).Scan(&fbMedia); err != nil || fbMedia != "[]" {
		t.Fatalf("text-only post must have no media: %q, %v", fbMedia, err)
	}
}

func TestPublishSocialFailsWithAFixableMessage(t *testing.T) {
	cases := map[string]struct {
		igUser, description, want string
	}{
		"sem bloco":          {"IG1", "só texto", "bloco"},
		"instagram sem foto": {"IG1", postBlock(time.Now().Add(time.Hour), ""), "precisa de imagem"},
		"conexão sem ig":     {"", postBlock(time.Now().Add(time.Hour), `,"plataformas":["instagram"]`), "Instagram"},
		"data passada":       {"IG1", postBlock(time.Now().Add(-48*time.Hour), ""), "já passou"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSocialHarness(t, c.igUser)
			s.child("post quebrado", "in_review", c.description)
			status, msg := func() (string, string) { s.step(2); return s.runStatus() }()
			if status != "failed" || !strings.Contains(msg, c.want) || !strings.Contains(msg, "post quebrado") {
				t.Fatalf("status %q, message %q (wanted %q)", status, msg, c.want)
			}
			if s.queued() != 0 {
				t.Fatalf("a broken batch must queue nothing, queued %d", s.queued())
			}
		})
	}
}

func TestPublishSocialTestRunNeverQueues(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	s.child("post", "in_review", postBlock(time.Now().Add(time.Hour), `,"plataformas":["facebook"]`))
	// A test run carries its own graph.
	if _, err := s.pool.Exec(context.Background(), `UPDATE ext_flow_run SET graph = (SELECT graph FROM ext_flow_version WHERE workspace_id = $1 LIMIT 1) WHERE id = $2`, s.ws, s.run); err != nil {
		t.Fatal(err)
	}
	s.step(2)
	if s.queued() != 0 {
		t.Fatalf("a test run must never queue posts, queued %d", s.queued())
	}
	var simulated bool
	if err := s.pool.QueryRow(context.Background(), `SELECT (output->>'simulado')::boolean FROM ext_flow_node_run WHERE run_id = $1 AND node_id = 'publicar'`, s.run).Scan(&simulated); err != nil || !simulated {
		t.Fatalf("expected simulado=true: %v, %v", simulated, err)
	}
}

// metaServer is a fake Graph API that records what the publisher sends.
type metaServer struct {
	mu       sync.Mutex
	paths    []string
	failCode int
}

func (m *metaServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.paths = append(m.paths, r.Method+" "+r.URL.Path)
		if m.failCode != 0 {
			w.WriteHeader(400)
			_, _ = fmt.Fprintf(w, `{"error":{"message":"falha","code":%d}}`, m.failCode)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/photos"):
			_, _ = w.Write([]byte(`{"id":"PHOTO"}`))
		case strings.HasSuffix(r.URL.Path, "/feed"):
			_, _ = w.Write([]byte(`{"id":"FB_POST"}`))
		case strings.HasSuffix(r.URL.Path, "/media"):
			_, _ = w.Write([]byte(`{"id":"CONTAINER"}`))
		case strings.HasSuffix(r.URL.Path, "/media_publish"):
			_, _ = w.Write([]byte(`{"id":"IG_MEDIA"}`))
		default:
			_, _ = w.Write([]byte(`{"status_code":"FINISHED"}`))
		}
	})
}

func TestSocialPublisherTick(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	box, err := NewSecretBox(testKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := box.Seal("tok")
	if _, err := s.pool.Exec(ctx, `UPDATE ext_social_connection SET token_enc = $2 WHERE id = $1`, s.conn, sealed); err != nil {
		t.Fatal(err)
	}
	fake := &metaServer{}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	publisher := &SocialPublisher{
		Pool: s.pool, Secrets: box,
		Meta:     &Meta{HTTP: srv.Client(), Base: srv.URL, Version: "v1", Sleep: func(time.Duration) {}},
		MediaURL: func(_ context.Context, id string) string { return "https://exemplo.com/" + id },
	}
	enqueue := func(issue pgtype.UUID, platform string, at time.Time) pgtype.UUID {
		var id pgtype.UUID
		err := s.pool.QueryRow(ctx, `INSERT INTO ext_social_post (workspace_id, connection_id, run_id, issue_id, platform, caption, media, scheduled_for)
			VALUES ($1, $2, $3, $4, $5, 'Olá', '[{"attachment_id":"a1"}]', $6) RETURNING id`, s.ws, s.conn, s.run, issue, platform, at).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	statusOf := func(id pgtype.UUID) (status, errMsg string, attempts int) {
		if err := s.pool.QueryRow(ctx, `SELECT status, error, attempts FROM ext_social_post WHERE id = $1`, id).Scan(&status, &errMsg, &attempts); err != nil {
			t.Fatal(err)
		}
		return
	}
	newIssue := func() pgtype.UUID { return pgtype.UUID{Bytes: uuid.New(), Valid: true} }

	fbLater := enqueue(newIssue(), PlatformFacebook, time.Now().Add(72*time.Hour))
	igLater := enqueue(newIssue(), PlatformInstagram, time.Now().Add(72*time.Hour))
	igDue := enqueue(newIssue(), PlatformInstagram, time.Now().Add(-time.Minute))
	if err := publisher.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := statusOf(fbLater); st != "scheduled" {
		t.Fatalf("a future Facebook post is handed to Meta to schedule, got %q", st)
	}
	if st, _, _ := statusOf(igLater); st != "queued" {
		t.Fatalf("a future Instagram post waits for its time, got %q", st)
	}
	if st, _, _ := statusOf(igDue); st != "published" {
		t.Fatalf("a due Instagram post is published, got %q", st)
	}
	var ext string
	_ = s.pool.QueryRow(ctx, `SELECT external_id FROM ext_social_post WHERE id = $1`, igDue).Scan(&ext)
	if ext != "IG_MEDIA" {
		t.Fatalf("external id %q", ext)
	}

	// A bad token is permanent: no retry loop, and the reason is kept.
	fake.failCode = 190
	bad := enqueue(newIssue(), PlatformInstagram, time.Now().Add(-time.Minute))
	_ = publisher.Tick(ctx)
	if st, msg, _ := statusOf(bad); st != "failed" || !strings.Contains(msg, "190") {
		t.Fatalf("expected a permanent failure, got %q %q", st, msg)
	}

	// A Meta outage is temporary: back in the queue, later, with the attempt counted.
	fake.failCode = 2
	flaky := enqueue(newIssue(), PlatformInstagram, time.Now().Add(-time.Minute))
	_ = publisher.Tick(ctx)
	st, _, attempts := statusOf(flaky)
	var wait time.Duration
	_ = s.pool.QueryRow(ctx, `SELECT next_attempt_at - now() FROM ext_social_post WHERE id = $1`, flaky).Scan(&wait)
	if st != "queued" || attempts != 1 || wait < time.Minute {
		t.Fatalf("expected a delayed retry, got %q attempts=%d wait=%v", st, attempts, wait)
	}
}
