// Tests for the client approval link and the publish_social gate, against a real
// Postgres (skipped without DATABASE_URL).
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

func approvalFlags() *featureflag.Service {
	p := featureflag.NewStaticProvider()
	p.Set(FlagClientApproval, featureflag.Rule{Default: true})
	return featureflag.NewService(p)
}

// link stores an approval for the issue's current content and returns its token.
func (s *socialHarness) link(issue pgtype.UUID) (token, hash string) {
	s.t.Helper()
	ctx := context.Background()
	var description string
	if err := s.pool.QueryRow(ctx, `SELECT description FROM issue WHERE id = $1`, issue).Scan(&description); err != nil {
		s.t.Fatal(err)
	}
	block, err := ParsePostBlock(description)
	if err != nil {
		s.t.Fatal(err)
	}
	content, err := buildContent(ctx, s.pool, s.ws, issue, block)
	if err != nil {
		s.t.Fatal(err)
	}
	token, hash = uuid.NewString(), content.hash()
	s.seedRows(`INSERT INTO ext_client_approval (workspace_id, issue_id, project_id, contact_name, contact_phone, token_hash, content_hash, expires_at, created_by)
		VALUES ($1, $2, $3, 'Ana', '5511999999999', $4, $5, $6, $7)`, s.ws, issue, uuid.New(), tokenHash(token), hash, time.Now().Add(time.Hour), uuid.New())
	s.t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})
	return token, hash
}

func (s *socialHarness) call(method, token string, form url.Values, decisions *[]ClientDecision) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	(&ApprovalPage{DB: s.pool, Flags: approvalFlags(), MediaPath: func(id string) string { return "/media/" + id },
		OnDecision: func(_ context.Context, d ClientDecision) error {
			*decisions = append(*decisions, d)
			return nil
		}}).Mount(r)
	req := httptest.NewRequest(method, "/api/ext-approval/"+token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// request calls a team handler as a member of the workspace.
func (s *socialHarness) request(h http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	req.Header.Set("X-User-ID", uuid.NewString())
	req = req.WithContext(middleware.SetMemberContext(req.Context(), uuid.UUID(s.ws.Bytes).String(), db.Member{}))
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

// publishWithApproval advances a new engine that requires approval.
func (s *socialHarness) publishWithApproval() (status string) {
	s.t.Helper()
	for range 2 {
		e := s.engine()
		e.RequireClientApproval = true
		if err := e.Advance(context.Background(), s.run); err != nil {
			s.t.Fatal(err)
		}
	}
	status, _ = s.runStatus()
	return status
}

func TestClientApprovalGatesPublishing(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	issue := s.child("post", "in_review", postBlock(time.Now().Add(48*time.Hour), ""))
	s.attach(issue, "image/jpeg")
	var decisions []ClientDecision

	if s.publishWithApproval(); s.queued() != 0 {
		t.Fatal("must not publish without approval")
	}
	token, hash := s.link(issue)
	if w := s.call(http.MethodGet, token, nil, &decisions); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Aprovar") || !strings.Contains(w.Body.String(), "/media/") {
		t.Fatalf("page: %d %s", w.Code, w.Body.String())
	}
	if s.publishWithApproval(); s.queued() != 0 || len(decisions) != 0 {
		t.Fatal("opening the link must not decide anything")
	}
	if w := s.call(http.MethodPost, token, url.Values{"decision": {"changes"}, "content": {hash}}, &decisions); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("changes without text: %d", w.Code)
	}
	if w := s.call(http.MethodPost, token, url.Values{"decision": {"approve"}, "content": {hash}}, &decisions); w.Code != http.StatusOK || len(decisions) != 1 || decisions[0].Answer != AnswerApproved {
		t.Fatalf("approve: %d %+v", w.Code, decisions)
	}
	// A second answer changes nothing.
	s.call(http.MethodPost, token, url.Values{"decision": {"changes"}, "feedback": {"x"}, "content": {hash}}, &decisions)
	if len(decisions) != 1 {
		t.Fatal("a link must be answered only once")
	}
	if status := s.publishWithApproval(); status != "completed" || s.queued() != 2 {
		t.Fatalf("approved post must be queued: %s, %d", status, s.queued())
	}
}

func TestClientApprovalIsVoidedByEdits(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	issue := s.child("post", "in_review", postBlock(time.Now().Add(48*time.Hour), ""))
	s.attach(issue, "image/jpeg")
	var decisions []ClientDecision
	token, hash := s.link(issue)

	// New art after the link was sent: the client has not seen it.
	s.attach(issue, "image/png")
	if w := s.call(http.MethodPost, token, url.Values{"decision": {"approve"}, "content": {hash}}, &decisions); w.Code != http.StatusGone || len(decisions) != 0 {
		t.Fatalf("stale link: %d %+v", w.Code, decisions)
	}

	token, hash = s.link(issue)
	if _, err := s.pool.Exec(context.Background(), `UPDATE ext_client_approval SET created_at = now() + interval '1 second' WHERE token_hash = $1`, tokenHash(token)); err != nil {
		t.Fatal(err)
	}
	s.call(http.MethodPost, token, url.Values{"decision": {"approve"}, "content": {hash}}, &decisions)
	// And after the approval: it no longer matches.
	s.attach(issue, "image/gif")
	if s.publishWithApproval(); s.queued() != 0 {
		t.Fatal("an edited post must not be published")
	}
}

func TestClientApprovalCreate(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	project := uuid.New()
	issue := s.child("post", "in_review", postBlock(time.Now().Add(48*time.Hour), ""))
	s.attach(issue, "image/jpeg")
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})
	api := &API{DB: s.pool, Flags: approvalFlags()}
	create := func() (int, ClientApproval) {
		w := s.request(api.createClientApproval, http.MethodPost, `{"issue_id":"`+uuid.UUID(issue.Bytes).String()+`"}`)
		var out ClientApproval
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	if code, _ := create(); code != http.StatusUnprocessableEntity {
		t.Fatalf("without a contact: %d", code)
	}
	s.seedRows(`INSERT INTO project_resource (workspace_id, project_id, resource_type, resource_ref) VALUES ($1, $2, 'contact', '{"name":"Ana","phone":"5511999999999"}')`, s.ws, project)
	code, first := create()
	if code != http.StatusCreated || first.ContactPhone != "5511999999999" || !strings.HasPrefix(first.Path, "/api/ext-approval/") {
		t.Fatalf("create: %d %+v", code, first)
	}
	if code, _ := create(); code != http.StatusCreated {
		t.Fatalf("second link: %d", code)
	}
	var pending int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ext_client_approval WHERE workspace_id = $1 AND status = 'pending'`, s.ws).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("only the newest link may stay live: %d, %v", pending, err)
	}

	current := func() bool {
		id := uuid.UUID(issue.Bytes).String()
		req := httptest.NewRequest(http.MethodGet, "/?issue_id="+id, nil)
		req = req.WithContext(middleware.SetMemberContext(req.Context(), uuid.UUID(s.ws.Bytes).String(), db.Member{}))
		w := httptest.NewRecorder()
		api.listClientApprovals(w, req)
		var out []ClientApproval
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out) == 0 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		return out[0].Current
	}
	if !current() {
		t.Fatal("an untouched post must be current")
	}
	s.attach(issue, "image/png")
	if current() {
		t.Fatal("a changed post must not be current")
	}
}
