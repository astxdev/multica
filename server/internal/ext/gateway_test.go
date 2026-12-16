// Integration tests for the model gateway and the /api/ext routes against a
// real Postgres and a fake LiteLLM.
package ext_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext"
	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func pgID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

// fixture seeds one model bound to one agent inside a transaction that is
// rolled back at the end of the test.
func fixture(t *testing.T, toolCalling bool) (pgx.Tx, db.Agent) {
	t.Helper()
	ctx := context.Background()
	tx, err := testPool(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	agent := db.Agent{ID: pgID(uuid.New()), WorkspaceID: pgID(uuid.New())}
	model := uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO ext_model (id, workspace_id, display_name, provider, gateway_id, tool_calling, anthropic_format) VALUES ($1, $2, 'GLM', 'openrouter', 'glm', $3, true)`, model, agent.WorkspaceID, toolCalling); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ext_agent_model (agent_id, workspace_id, model_id) VALUES ($1, $2, $3)`, agent.ID, agent.WorkspaceID, model); err != nil {
		t.Fatal(err)
	}
	return tx, agent
}

func fakeLiteLLM(t *testing.T, status int, seen *map[string]any) *ext.Gateway {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key/generate" || r.Header.Get("Authorization") != "Bearer master-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if seen != nil {
			_ = json.NewDecoder(r.Body).Decode(seen)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"key":"sk-task-key"}`))
	}))
	t.Cleanup(srv.Close)
	return ext.NewGateway(flagService(ext.FlagModelGateway, true), ext.GatewayConfig{
		AdminURL: srv.URL, AgentURL: "http://127.0.0.1:4000", MasterKey: "master-secret", TaskBudgetUSD: 2,
	})
}

func TestGatewayMintsScopedKey(t *testing.T) {
	tx, agent := fixture(t, true)
	seen := map[string]any{}
	got, err := fakeLiteLLM(t, 200, &seen).Resolve(context.Background(), db.New(tx), agent, "claude", pgID(uuid.New()))
	if err != nil || got == nil {
		t.Fatalf("got %v, err %v", got, err)
	}
	if got.Model != "glm" || got.Env["ANTHROPIC_AUTH_TOKEN"] != "sk-task-key" || got.Env["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:4000" {
		t.Fatalf("unexpected override: %+v", got)
	}
	for k, v := range got.Env {
		if strings.Contains(v, "master-secret") {
			t.Fatalf("master key leaked into %s", k)
		}
	}
	if models, _ := seen["models"].([]any); len(models) != 1 || models[0] != "glm" || seen["max_budget"] != 2.0 || seen["duration"] != "24h" {
		t.Fatalf("key is not scoped as expected: %v", seen)
	}
}

func TestGatewayLeavesUnboundAgentAlone(t *testing.T) {
	tx, agent := fixture(t, true)
	agent.ID = pgID(uuid.New())
	got, err := fakeLiteLLM(t, 200, nil).Resolve(context.Background(), db.New(tx), agent, "claude", pgID(uuid.New()))
	if got != nil || err != nil {
		t.Fatalf("got %v, err %v; want nil, nil", got, err)
	}
}

func TestGatewayIgnoresBindingFromAnotherWorkspace(t *testing.T) {
	tx, agent := fixture(t, true)
	agent.WorkspaceID = pgID(uuid.New())
	got, err := fakeLiteLLM(t, 200, nil).Resolve(context.Background(), db.New(tx), agent, "claude", pgID(uuid.New()))
	if got != nil || err != nil {
		t.Fatalf("got %v, err %v; want nil, nil", got, err)
	}
}

func TestGatewayFailsClosed(t *testing.T) {
	cases := []struct {
		name        string
		toolCalling bool
		harness     string
		mutate      func(*ext.Gateway)
	}{
		{"litellm error", true, "claude", nil},
		{"litellm unreachable", true, "claude", func(g *ext.Gateway) { g.Config.AdminURL = "http://127.0.0.1:1" }},
		{"not configured", true, "claude", func(g *ext.Gateway) { g.Config = ext.GatewayConfig{} }},
		{"no tool calling", false, "claude", nil},
		{"unsupported harness", true, "codex", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx, agent := fixture(t, tc.toolCalling)
			status := 200
			if tc.name == "litellm error" {
				status = 500
			}
			g := fakeLiteLLM(t, status, nil)
			if tc.mutate != nil {
				tc.mutate(g)
			}
			got, err := g.Resolve(context.Background(), db.New(tx), agent, tc.harness, pgID(uuid.New()))
			if err == nil || got != nil {
				t.Fatalf("got %v, err %v; want an error", got, err)
			}
		})
	}
}

func TestGatewayFlagOff(t *testing.T) {
	tx, agent := fixture(t, true)
	g := fakeLiteLLM(t, 200, nil)
	g.Flags = flagService(ext.FlagModelGateway, false)
	got, err := g.Resolve(context.Background(), db.New(tx), agent, "claude", pgID(uuid.New()))
	if got != nil || err != nil {
		t.Fatalf("got %v, err %v; want nil, nil", got, err)
	}
}

func TestCatalogAPI(t *testing.T) {
	ctx := context.Background()
	tx, err := testPool(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	ws, runtimeID, agentID := uuid.New(), uuid.New(), uuid.New()
	seed := []struct {
		sql  string
		args []any
	}{
		{`SET LOCAL session_replication_role = replica`, nil},
		{`INSERT INTO agent_runtime (id, workspace_id, name, runtime_mode, provider) VALUES ($1, $2, 'vps', 'local', 'claude')`, []any{runtimeID, ws}},
		{`INSERT INTO agent (id, workspace_id, name, runtime_mode, runtime_id) VALUES ($1, $2, 'redator', 'local', $3)`, []any{agentID, ws, runtimeID}},
	}
	for _, s := range seed {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("%s: %v", s.sql, err)
		}
	}
	r := chi.NewRouter()
	api := &ext.API{DB: tx, Flags: flagService(ext.FlagModelGateway, true)}
	api.Mount(r, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(middleware.SetMemberContext(req.Context(), ws.String(), db.Member{})))
		})
	})
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	create := func(gatewayID string, tools bool) string {
		body, _ := json.Marshal(ext.Model{DisplayName: gatewayID, Provider: "openrouter", GatewayID: gatewayID, ToolCalling: tools, AnthropicFormat: true})
		rec := call("POST", "/api/ext/models", string(body))
		if rec.Code != 201 {
			t.Fatalf("create %s: %d %s", gatewayID, rec.Code, rec.Body)
		}
		var m ext.Model
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m.ID
	}
	good, noTools := create("glm", true), create("no-tools", false)

	// RF-04: a model without tool calling is not offered to Claude Code...
	rec := call("GET", "/api/ext/agents", "")
	var agents []ext.AgentBinding
	if err := json.Unmarshal(rec.Body.Bytes(), &agents); err != nil || len(agents) != 1 {
		t.Fatalf("agents: %d %s", rec.Code, rec.Body)
	}
	if got := agents[0].CompatibleModelIDs; len(got) != 1 || got[0] != good {
		t.Fatalf("compatible models = %v, want only %s", got, good)
	}
	// ...and is rejected even if requested directly.
	path := "/api/ext/agents/" + agentID.String() + "/model"
	if rec := call("PUT", path, `{"model_id":"`+noTools+`"}`); rec.Code != 422 {
		t.Fatalf("bind incompatible: %d %s", rec.Code, rec.Body)
	}
	if rec := call("PUT", path, `{"model_id":"`+good+`"}`); rec.Code != 204 {
		t.Fatalf("bind: %d %s", rec.Code, rec.Body)
	}
	if rec := call("DELETE", "/api/ext/models/"+good, ""); rec.Code != 409 {
		t.Fatalf("delete model in use: %d %s", rec.Code, rec.Body)
	}
	if rec := call("PUT", "/api/ext/agents/"+uuid.NewString()+"/model", `{"model_id":"`+good+`"}`); rec.Code != 404 {
		t.Fatalf("bind foreign agent: %d %s", rec.Code, rec.Body)
	}
	if rec := call("GET", "/api/ext/runtimes", ""); rec.Code != 404 {
		t.Fatalf("runtime routes with flag off: %d", rec.Code)
	}
}
