package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/ext"
)

func TestClientDecisionAndPublicationMoveTheIssue(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	w := httptest.NewRecorder()
	testHandler.CreateIssue(w, newRequest("POST", "/api/issues?workspace_id="+testWorkspaceID, map[string]any{
		"title": "client decision " + time.Now().Format(time.RFC3339Nano), "status": "in_review",
	}))
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var created IssueResponse
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = testPool.Exec(ctx, `DELETE FROM issue WHERE id = $1`, created.ID) })
	ws, id := parseUUID(testWorkspaceID), parseUUID(created.ID)

	is := func(want string) {
		t.Helper()
		var got string
		if err := testPool.QueryRow(ctx, `SELECT status FROM issue WHERE id = $1`, created.ID).Scan(&got); err != nil || got != want {
			t.Fatalf("status = %q, want %q (%v)", got, want, err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(testHandler.ApplyClientDecision(ctx, ws, id, ext.AnswerChanges))
	is("blocked")
	must(testHandler.ApplyClientDecision(ctx, ws, id, ext.AnswerRejected))
	is("cancelled")
	// A cancelled post stays cancelled.
	must(testHandler.ApplyClientDecision(ctx, ws, id, ext.AnswerApproved))
	is("cancelled")
	_, err := testPool.Exec(ctx, `UPDATE issue SET status = 'blocked' WHERE id = $1`, created.ID)
	must(err)
	must(testHandler.ApplyClientDecision(ctx, ws, id, ext.AnswerApproved))
	is("done")
	must(testHandler.MarkIssuePublished(ctx, ws, id))
	is("published")
	// What is already on the networks is not reopened by a late answer.
	must(testHandler.ApplyClientDecision(ctx, ws, id, ext.AnswerChanges))
	is("published")
}
