// Tests for one link covering several posts, against a real Postgres (skipped
// without DATABASE_URL).
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

func TestClientApprovalBatch(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	project := uuid.New()
	s.seedRows(`INSERT INTO project (id, workspace_id, title) VALUES ($1, $2, 'cliente')`, project, s.ws)
	var posts []pgtype.UUID
	var ids []string
	for _, name := range []string{"um", "dois", "tres"} {
		issue := s.child(name, "in_review", postBlock(time.Now().Add(48*time.Hour), ""))
		s.attach(issue, "image/jpeg")
		if _, err := s.pool.Exec(ctx, `UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project); err != nil {
			t.Fatal(err)
		}
		posts, ids = append(posts, issue), append(ids, util.UUIDToString(issue))
	}
	s.seedRows(`INSERT INTO project_resource (workspace_id, project_id, resource_type, resource_ref)
		VALUES ($1, $2, 'contact', '{"name":"Ana Souza","phone":"5511999999999"}')`, s.ws, project)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})

	api := &API{DB: s.pool}
	body, _ := json.Marshal(map[string]any{"issue_ids": ids})
	res := s.request(api.createApprovalBatch, http.MethodPost, string(body))
	if res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	var batch ApprovalBatch
	if err := json.Unmarshal(res.Body.Bytes(), &batch); err != nil || batch.Count != 3 {
		t.Fatalf("%v %+v", err, batch)
	}
	token := strings.TrimPrefix(batch.Path, "/api/ext-approval/")

	var decisions []ClientDecision
	page := s.call(http.MethodGet, token, nil, &decisions)
	if page.Code != http.StatusOK || strings.Count(page.Body.String(), "<article") != 3 || !strings.Contains(page.Body.String(), "0 de 3 respondidos") {
		t.Fatalf("page: %d %s", page.Code, page.Body.String())
	}
	row := func(issue pgtype.UUID) (id, hash string) {
		if err := s.pool.QueryRow(ctx, `SELECT id::text, content_hash FROM ext_client_approval WHERE issue_id = $1`, issue).Scan(&id, &hash); err != nil {
			t.Fatal(err)
		}
		return id, hash
	}
	if w := s.call(http.MethodPost, token, url.Values{"decision": {"approve"}}, &decisions); w.Code != http.StatusBadRequest {
		t.Fatalf("an answer must say which post: %d", w.Code)
	}
	id, hash := row(posts[0])
	w := s.call(http.MethodPost, token, url.Values{"item": {id}, "content": {hash}, "decision": {"changes"}, "feedback": {"trocar a foto"}}, &decisions)
	if w.Code != http.StatusOK || len(decisions) != 1 || decisions[0].Answer == AnswerApproved || !strings.Contains(w.Body.String(), "1 de 3 respondidos") {
		t.Fatalf("changes: %d %+v", w.Code, decisions)
	}

	// The third post changes after the link was sent: "approve all" must leave it.
	form := url.Values{"decision": {"approve_all"}}
	for _, issue := range posts[1:] {
		id, hash := row(issue)
		form.Set("content_"+id, hash)
	}
	s.attach(posts[2], "image/png")
	w = s.call(http.MethodPost, token, form, &decisions)
	if w.Code != http.StatusOK || len(decisions) != 2 || decisions[1].Answer != AnswerApproved || decisions[1].IssueID != posts[1] {
		t.Fatalf("approve all: %d %+v", w.Code, decisions)
	}

	// A link with several posts waiting is sent and reminded once.
	var fail bool
	var sent []map[string]string
	hermes := fakeHermes(t, &fail, &sent)
	api.Hermes = hermes
	body, _ = json.Marshal(map[string]any{"issue_ids": ids, "send": true})
	if res = s.request(api.createApprovalBatch, http.MethodPost, string(body)); res.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", res.Code, res.Body.String())
	}
	if len(sent) != 1 || !strings.Contains(sent[0]["message"], "3 posts") {
		t.Fatalf("message: %+v", sent)
	}
	later := time.Now().In(saoPaulo).Add(48 * time.Hour)
	later = time.Date(later.Year(), later.Month(), later.Day(), 12, 0, 0, 0, saoPaulo)
	for !businessHours(later) {
		later = later.Add(24 * time.Hour)
	}
	for _, at := range []time.Time{later, later.Add(time.Hour)} {
		if err := (&ApprovalReminder{DB: s.pool, Hermes: hermes, Now: func() time.Time { return at }}).Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 || !strings.Contains(sent[1]["message"], "posts") {
		t.Fatalf("exactly one reminder: %+v", sent)
	}

	// Only the posts of the same project are offered together.
	res = s.request(api.createApprovalBatch, http.MethodPost, `{"issue_ids":["`+ids[0]+`","`+util.UUIDToString(s.child("fora", "in_review", postBlock(time.Now().Add(time.Hour), "")))+`"]}`)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mixed projects: %d %s", res.Code, res.Body.String())
	}
}
