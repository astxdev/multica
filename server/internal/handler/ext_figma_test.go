// Test of the Figma art delivery, against a real Postgres.
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/ext"
)

func TestDeliverArtPostsTheSlidesInOrder(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	original := testHandler.Storage
	storage := &mockStorage{}
	testHandler.Storage = storage
	t.Cleanup(func() { testHandler.Storage = original })

	w := httptest.NewRecorder()
	testHandler.CreateIssue(w, newRequest("POST", "/api/issues?workspace_id="+testWorkspaceID, map[string]any{
		"title": "figma art " + time.Now().Format(time.RFC3339Nano), "status": "in_review",
	}))
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var created IssueResponse
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM ext_figma_export WHERE issue_id = $1`, created.ID)
		_, _ = testPool.Exec(ctx, `DELETE FROM issue WHERE id = $1`, created.ID)
	})

	files := []ext.ArtFile{{Name: "figma-01.png", Data: []byte("one")}, {Name: "figma-02.png", Data: []byte("two")}}
	if err := testHandler.DeliverArt(ctx, parseUUID(testWorkspaceID), parseUUID(created.ID), parseUUID(testUserID), files); err != nil {
		t.Fatal(err)
	}

	rows, err := testPool.Query(ctx, `
		SELECT a.filename FROM ext_figma_export f
		JOIN comment c ON c.id = f.comment_id AND c.author_type = 'member'
		JOIN attachment a ON a.comment_id = c.id AND a.issue_id = f.issue_id
		WHERE f.issue_id = $1 ORDER BY a.created_at, a.id`, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"figma-01.png", "figma-02.png"}) || len(storage.files) != 2 {
		t.Fatalf("delivered %v, stored %d", names, len(storage.files))
	}
}
