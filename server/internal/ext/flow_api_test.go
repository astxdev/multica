// End-to-end test of the flow API against a real Postgres: decision, retry and
// webhook authentication.
package ext

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/multica-ai/multica/server/pkg/featureflag"
)

func TestFlowWebhook(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	if _, err := h.pool.Exec(ctx, `
		INSERT INTO ext_service (flow_id, workspace_id, version_id, webhook_token_hash, updated_by)
		SELECT flow_id, workspace_id, version_id, $2, created_by FROM ext_flow_run WHERE id = $1`, h.run, hashToken("segredo-"+h.run.String())); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FF_EXT_FLOWS", "true")
	api := &API{DB: h.pool, Flags: featureflag.NewService(featureflag.NewEnvProvider("FF_"))}
	router := chi.NewRouter()
	router.Post("/hook/{token}", api.Webhook)
	post := func(token, body string) int {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hook/"+token, strings.NewReader(body)))
		return rec.Code
	}
	if code := post("errado", `{}`); code != http.StatusNotFound {
		t.Fatalf("wrong token: got %d", code)
	}
	if code := post("segredo-"+h.run.String(), `[1]`); code != http.StatusBadRequest {
		t.Fatalf("non-object input: got %d", code)
	}
	if code := post("segredo-"+h.run.String(), `{"texto":"oi"}`); code != http.StatusAccepted {
		t.Fatalf("valid call: got %d", code)
	}
	var n int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM ext_flow_run WHERE workspace_id = $1 AND trigger = 'webhook'`, h.ws).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected one webhook run, got %d, %v", n, err)
	}
}
