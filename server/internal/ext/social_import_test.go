package ext

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// accountsStub answers me/accounts in two cursor pages and debug_token.
func accountsStub(t *testing.T, expiresAt *int64) *Meta {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/debug_token"):
			_, _ = w.Write([]byte(`{"data":{"expires_at":` + strconv.FormatInt(*expiresAt, 10) + `}}`))
		case r.URL.Query().Get("after") == "":
			_, _ = w.Write([]byte(`{"data":[{"id":"P1","name":"Zeta","access_token":"page-token-1","tasks":["CREATE_CONTENT"],"instagram_business_account":{"id":"IG1","username":"zeta"}}],"paging":{"cursors":{"after":"c1"},"next":"https://example.invalid/?access_token=user-token"}}`))
		default:
			_, _ = w.Write([]byte(`{"data":[{"id":"P2","name":"Alfa","access_token":"page-token-2","tasks":["ANALYZE"]}]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return &Meta{HTTP: srv.Client(), Base: srv.URL, Version: "v1"}
}

func TestMetaPagesFollowsCursor(t *testing.T) {
	var never int64
	m := accountsStub(t, &never)
	pages, err := m.Pages(context.Background(), "user-token")
	if err != nil || len(pages) != 2 {
		t.Fatalf("pages: %+v, %v", pages, err)
	}
	if !pages[0].CanPublish || pages[0].IGUsername != "zeta" || pages[1].CanPublish || pages[1].IGUserID != "" {
		t.Fatalf("pages: %+v", pages)
	}
}

func TestImportPagesAPI(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	t.Setenv("FF_EXT_FLOWS", "true")
	t.Setenv(secretsKeyEnv, testKey)
	t.Cleanup(func() {
		for _, table := range []string{"ext_social_connection", "ext_social_account", "project"} {
			_, _ = h.pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
		}
	})
	project := uuid.New()
	h.seedRows(`INSERT INTO project (id, workspace_id, title) VALUES ($1, $2, 'Zeta')`, project, h.ws)

	expiresAt := time.Now().Add(time.Hour).Unix()
	api := &API{DB: h.pool, Flags: featureflag.NewService(featureflag.NewEnvProvider("FF_")), Meta: accountsStub(t, &expiresAt)}
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-User-ID", uuid.NewString())
			next.ServeHTTP(w, r.WithContext(middleware.SetMemberContext(r.Context(), h.ws.String(), db.Member{})))
		})
	})
	api.mountSocial(router)
	request := func(method, path, body string) (int, string) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	call := func(path, body string) (int, string) { return request(http.MethodPost, path, body) }
	list := `{"token":"user-token"}`
	pick := `{"token":"user-token","items":[{"page_id":"P1","project_id":"` + project.String() + `"}]}`

	if code, _ := call("/social/pages", list); code != http.StatusUnprocessableEntity {
		t.Fatalf("a token about to expire must be refused, got %d", code)
	}
	expiresAt = 0
	code, body := call("/social/pages", list)
	if code != http.StatusOK || strings.Contains(body, "page-token") || strings.Index(body, "Alfa") > strings.Index(body, "Zeta") {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, body := call("/social/import", `{"token":"user-token","items":[{"page_id":"P2","project_id":""}]}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("a Page without publishing rights must be refused, got %d %s", code, body)
	}
	if code, body := call("/social/import", pick); code != http.StatusOK || !strings.Contains(body, `"created":1`) {
		t.Fatalf("import: %d %s", code, body)
	}
	if code, body := call("/social/import", pick); code != http.StatusOK || !strings.Contains(body, `"updated":1`) {
		t.Fatalf("a second import must update: %d %s", code, body)
	}

	var count int
	var sealed []byte
	var tied string
	if err := h.pool.QueryRow(ctx, `SELECT count(*) OVER (), token_enc, project_id::text FROM ext_social_connection WHERE workspace_id = $1`, h.ws).Scan(&count, &sealed, &tied); err != nil {
		t.Fatal(err)
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if token, err := box.Open(sealed); err != nil || token != "page-token-1" || count != 1 || tied != project.String() {
		t.Fatalf("stored: %d connections, project %s, %v", count, tied, err)
	}
	if code, body := call("/social/pages", list); code != http.StatusOK || !strings.Contains(body, `"connected":true`) {
		t.Fatalf("list after import: %d %s", code, body)
	}

	// Nothing is kept unless asked.
	if code, _ := call("/social/pages", `{}`); code != http.StatusBadRequest {
		t.Fatalf("no token pasted or saved: got %d", code)
	}
	expiresAt = time.Now().Add(60 * 24 * time.Hour).Unix()
	if code, body := call("/social/pages", `{"token":"user-token","remember":true}`); code != http.StatusOK {
		t.Fatalf("remember: %d %s", code, body)
	}
	if code, body := request(http.MethodGet, "/social/account", ""); code != http.StatusOK || !strings.Contains(body, `"saved":true`) || !strings.Contains(body, `"expires_at":"2`) || strings.Contains(body, "user-token") {
		t.Fatalf("status: %d %s", code, body)
	}
	var kept []byte
	if err := h.pool.QueryRow(ctx, `SELECT token_enc FROM ext_social_account WHERE workspace_id = $1`, h.ws).Scan(&kept); err != nil || strings.Contains(string(kept), "user-token") {
		t.Fatalf("the kept token must be sealed: %v", err)
	}
	if code, body := call("/social/import", `{"items":[{"page_id":"P1","project_id":""}]}`); code != http.StatusOK || !strings.Contains(body, `"updated":1`) {
		t.Fatalf("import with the kept token: %d %s", code, body)
	}
	if code, _ := request(http.MethodDelete, "/social/account", ""); code != http.StatusNoContent {
		t.Fatalf("forget: %d", code)
	}
	if code, _ := call("/social/pages", `{}`); code != http.StatusBadRequest {
		t.Fatalf("a forgotten token must be gone, got %d", code)
	}
}
