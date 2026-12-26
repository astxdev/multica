// End-to-end test of the client records: the team registers a client and an
// agent reads it with that client's key only. Needs DATABASE_URL.
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

type memoryFiles map[string][]byte

func (m memoryFiles) Upload(_ context.Context, key string, data []byte, _, _ string) (string, error) {
	m[key] = data
	return key, nil
}

func (m memoryFiles) GetReader(_ context.Context, key string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m[key])), nil
}

func (m memoryFiles) Delete(_ context.Context, key string) { delete(m, key) }

func TestClientRecordsAndAgentAccess(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	t.Setenv("FF_EXT_CLIENTS", "true")
	t.Setenv("MULTICA_PUBLIC_URL", "https://multica.test")
	t.Cleanup(func() {
		for _, table := range []string{"ext_client", "ext_client_media_folder", "ext_client_file", "ext_catalog_item"} {
			_, _ = h.pool.Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", h.ws)
		}
	})

	files := memoryFiles{}
	api := &API{DB: h.pool, Flags: featureflag.NewService(featureflag.NewEnvProvider("FF_")), Files: files}
	router := chi.NewRouter()
	api.MountAgentClients(router)
	router.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(middleware.SetMemberContext(r.Context(), h.ws.String(), db.Member{})))
			})
		})
		api.mountClients(r)
	})

	do := func(req *http.Request) (int, []byte) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	call := func(method, path, body, key string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		code, out := do(req)
		return code, string(out)
	}
	newClient := func(name string) (id, key string) {
		code, out := call("POST", "/clients", `{"name":"`+name+`","services":["social_media"],"brand":{"figma_url":"https://figma.com/design/abc","figma_page":"Catálogo"}}`, "")
		var c ClientRecord
		if code != http.StatusCreated || json.Unmarshal([]byte(out), &c) != nil {
			t.Fatalf("create: %d %s", code, out)
		}
		code, out = call("POST", "/clients/"+c.ID+"/key", "", "")
		var k map[string]string
		if code != http.StatusCreated || json.Unmarshal([]byte(out), &k) != nil || k["brand_url"] != "https://multica.test/api/ext-brand/brand-assets" {
			t.Fatalf("key: %d %s", code, out)
		}
		return c.ID, k["key"]
	}
	id, key := newClient("ACME")
	otherID, otherKey := newClient("Outro")

	if code, out := call("POST", "/clients", `{"name":"x","project_id":"00000000-0000-0000-0000-000000000001"}`, ""); code != http.StatusBadRequest {
		t.Fatalf("foreign project accepted: %d %s", code, out)
	}
	if code, out := call("POST", "/clients/"+id+"/folders", `{"kind":"photo","label":"Fotos","drive_folder_id":"1AbcdefGhij_k"}`, ""); code != http.StatusCreated {
		t.Fatalf("folder: %d %s", code, out)
	}
	if code, _ := call("POST", "/clients/"+id+"/folders", `{"kind":"photo","label":"Fotos","drive_folder_id":"1AbcdefGhij_k"}`, ""); code != http.StatusConflict {
		t.Fatalf("duplicate folder: %d", code)
	}

	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	_ = mw.WriteField("category", "logo")
	_ = mw.WriteField("variant", "white")
	part, _ := mw.CreateFormFile("file", "logo.svg")
	_, _ = part.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/clients/"+id+"/files", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if code, out := do(req); code != http.StatusCreated {
		t.Fatalf("upload: %d %s", code, out)
	}

	code, out := call("GET", "/api/ext-brand/brand-files", "", key)
	var listed struct {
		Files []struct {
			Variant     string `json:"variant"`
			DownloadURL string `json:"download_url"`
		} `json:"files"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(out), &listed) != nil || len(listed.Files) != 1 || listed.Files[0].Variant != "white" {
		t.Fatalf("brand files: %d %s", code, out)
	}
	link := strings.TrimPrefix(listed.Files[0].DownloadURL, "https://multica.test")
	if code, out := call("GET", link, "", ""); code != http.StatusOK || !strings.HasPrefix(out, "<svg") {
		t.Fatalf("download: %d %s", code, out)
	}
	if code, _ := call("GET", strings.Replace(link, id, otherID, 1), "", ""); code != http.StatusForbidden {
		t.Fatalf("a link must not work for another client: %d", code)
	}

	for _, path := range []string{"brand-files", "media-folders"} {
		if code, out := call("GET", "/api/ext-brand/"+path, "", otherKey); code != http.StatusOK || strings.Contains(out, "logo") || strings.Contains(out, "Fotos") {
			t.Fatalf("isolation %s: %d %s", path, code, out)
		}
	}
	if code, _ := call("GET", "/api/ext-brand/media-folders", "", "mcli_errada"); code != http.StatusUnauthorized {
		t.Fatalf("wrong key: %d", code)
	}

	if code, out := call("POST", "/api/ext-brand/brand-catalog/items", `{"code":"S03","name":"Frase","format":"story","figma_node_id":"3:2"}`, key); code != http.StatusOK {
		t.Fatalf("item: %d %s", code, out)
	}
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("0", 32)
	if code, out := call("POST", "/api/ext-brand/brand-catalog/items/S03/preview", png, key); code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, out)
	}
	if code, _ := call("POST", "/api/ext-brand/brand-catalog/items/S03/preview", png, otherKey); code != http.StatusNotFound {
		t.Fatalf("other client wrote a preview: %d", code)
	}
	if code, out := call("GET", "/api/ext-brand/brand-catalog", "", key); code != http.StatusOK || !strings.Contains(out, `"status":"approved"`) || !strings.Contains(out, "preview_url\":\"https://") {
		t.Fatalf("catalog: %d %s", code, out)
	}

	if code, _ := call("DELETE", "/clients/"+id+"/key", "", ""); code != http.StatusNoContent {
		t.Fatal("revoke")
	}
	if code, _ := call("GET", "/api/ext-brand/brand-files", "", key); code != http.StatusUnauthorized {
		t.Fatalf("revoked key still works: %d", code)
	}
	if code, _ := call("GET", link, "", ""); code != http.StatusForbidden {
		t.Fatalf("revoked link still works: %d", code)
	}
	if code, _ := call("DELETE", "/clients/"+id, "", ""); code != http.StatusNoContent || len(files) != 0 {
		t.Fatalf("delete left files: %d %d", code, len(files))
	}
}
