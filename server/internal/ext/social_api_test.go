// End-to-end test of the social connections API against a real Postgres and a
// fake Meta server: the token is checked on Meta, sealed at rest and never
// returned.
package ext

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

func TestSocialConnectionsAPI(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	t.Setenv("FF_EXT_FLOWS", "true")
	t.Setenv(secretsKeyEnv, testKey)
	t.Cleanup(func() {
		for _, table := range []string{"ext_social_connection", "ext_social_post"} {
			_, _ = h.pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
		}
	})

	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-bom" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid OAuth access token","code":190}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"PAGE9","name":"Loja do Cliente","instagram_business_account":{"id":"IG9"}}`))
	}))
	t.Cleanup(meta.Close)

	api := &API{
		DB: h.pool, Flags: featureflag.NewService(featureflag.NewEnvProvider("FF_")),
		Meta: &Meta{HTTP: meta.Client(), Base: meta.URL, Version: "v1"},
	}
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-User-ID", uuid.NewString())
			next.ServeHTTP(w, r.WithContext(middleware.SetMemberContext(r.Context(), h.ws.String(), db.Member{})))
		})
	})
	api.mountSocial(router)

	call := func(method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}

	if code, _ := call(http.MethodPost, "/social/connections", `{"name":"Cliente","token":"token-ruim"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("a token Meta refuses must be rejected, got %d", code)
	}
	if code, _ := call(http.MethodPost, "/social/connections", `{"name":"","token":"token-bom"}`); code != http.StatusBadRequest {
		t.Fatalf("a missing name must be rejected, got %d", code)
	}
	code, body := call(http.MethodPost, "/social/connections", `{"name":"Cliente X","token":"token-bom"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	if strings.Contains(body, "token-bom") {
		t.Fatal("the token must never be returned")
	}
	var created SocialConnection
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.PageID != "PAGE9" || created.PageName != "Loja do Cliente" || !created.HasInstagram {
		t.Fatalf("created %+v, %v", created, err)
	}
	var sealed []byte
	if err := h.pool.QueryRow(ctx, `SELECT token_enc FROM ext_social_connection WHERE id = $1`, created.ID).Scan(&sealed); err != nil || strings.Contains(string(sealed), "token-bom") {
		t.Fatalf("the token must be sealed at rest: %v", err)
	}

	if code, body := call(http.MethodGet, "/social/connections", ""); code != http.StatusOK || strings.Contains(body, "token") || !strings.Contains(body, "Cliente X") {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, _ := call(http.MethodPost, "/social/connections/"+created.ID+"/test", ""); code != http.StatusOK {
		t.Fatalf("test connection: %d", code)
	}

	// Replacing a token must keep reaching the same Page and revive posts that died on the old one.
	h.seedRows(`INSERT INTO ext_social_post (workspace_id, connection_id, run_id, issue_id, platform, caption, scheduled_for, status, error)
		VALUES ($1, $2, $3, $4, 'instagram', 'x', $5, 'failed', 'Meta respondeu com erro 190: token expirado')`, h.ws, created.ID, h.run, uuid.New(), time.Now())
	if code, _ := call(http.MethodPut, "/social/connections/"+created.ID, `{"name":"Cliente X","token":"token-bom"}`); code != http.StatusOK {
		t.Fatalf("update: %d", code)
	}
	var status string
	if err := h.pool.QueryRow(ctx, `SELECT status FROM ext_social_post WHERE connection_id = $1`, created.ID).Scan(&status); err != nil || status != "queued" {
		t.Fatalf("a token swap must requeue posts that failed on the token, got %q, %v", status, err)
	}

	// A connection with posts waiting cannot be deleted.
	if code, _ := call(http.MethodDelete, "/social/connections/"+created.ID, ""); code != http.StatusConflict {
		t.Fatalf("delete with queued posts: got %d", code)
	}
	if _, err := h.pool.Exec(ctx, `UPDATE ext_social_post SET status = 'published' WHERE connection_id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(http.MethodDelete, "/social/connections/"+created.ID, ""); code != http.StatusNoContent {
		t.Fatalf("delete: got %d", code)
	}
}

func TestSocialConnectionsNeedSecretsKey(t *testing.T) {
	h := newFlowHarness(t)
	t.Setenv("FF_EXT_FLOWS", "true")
	t.Setenv(secretsKeyEnv, "")
	api := &API{DB: h.pool, Flags: featureflag.NewService(featureflag.NewEnvProvider("FF_"))}
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-User-ID", uuid.NewString())
			next.ServeHTTP(w, r.WithContext(middleware.SetMemberContext(r.Context(), h.ws.String(), db.Member{})))
		})
	})
	api.mountSocial(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/social/connections", strings.NewReader(`{"name":"x","token":"y"}`)))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "EXT_SECRETS_KEY") {
		t.Fatalf("expected a clear 503, got %d %s", rec.Code, rec.Body.String())
	}
}
