// HTTP API for the fork features: model catalog, agent-model bindings and
// per-runtime limits. Every route is restricted to human workspace
// owners/admins; an agent must not be able to change its own model or limit.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// API serves /api/ext.
type API struct {
	DB    db.DBTX
	Flags *featureflag.Service
	// NextRun computes the next fire time of a cron expression (flow schedules).
	NextRun func(cron, timezone string) (time.Time, error)
	// Meta is the Graph API client for social connections; defaults to production.
	Meta *Meta
	// Hermes sends approval links by WhatsApp; nil when not configured.
	Hermes *Hermes
	// Files stores the clients' brand files; nil when storage is not configured.
	Files FileStore
	// Art refreshes posts from Figma; nil when storage is not configured.
	Art *ArtSync
}

// Model is a catalog entry (RF-01).
type Model struct {
	ID              string  `json:"id"`
	DisplayName     string  `json:"display_name"`
	Provider        string  `json:"provider"`
	GatewayID       string  `json:"gateway_id"`
	ToolCalling     bool    `json:"tool_calling"`
	AnthropicFormat bool    `json:"anthropic_format"`
	ContextWindow   int32   `json:"context_window"`
	CostInput       float64 `json:"cost_input"`
	CostOutput      float64 `json:"cost_output"`
	IsLocal         bool    `json:"is_local"`
}

// AgentBinding is one agent with its gateway model, if any.
type AgentBinding struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Harness            string   `json:"harness"`
	ModelID            *string  `json:"model_id"`
	FallbackModelID    *string  `json:"fallback_model_id"`
	CompatibleModelIDs []string `json:"compatible_model_ids"`
}

// RuntimeLimit is one runtime with its parallelism cap, if any.
type RuntimeLimit struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MaxParallel *int32 `json:"max_parallel"`
}

// Mount registers the routes. r must already authenticate the user; guards
// must enforce workspace owner/admin and a human actor.
func (a *API) Mount(r chi.Router, guards ...func(http.Handler) http.Handler) {
	r.Route("/api/ext", func(r chi.Router) {
		r.Use(guards...)
		r.Get("/config", a.getConfig)
		a.mountGuardrails(r)
		a.mountVersions(r)
		a.mountAgentCards(r)
		a.mountFlows(r)
		a.mountSocial(r)
		a.mountClientApprovals(r)
		a.mountClients(r)
		r.Group(func(r chi.Router) {
			r.Use(a.requireFlag(FlagModelGateway))
			r.Get("/models", a.listModels)
			r.Post("/models", a.saveModel)
			r.Put("/models/{id}", a.saveModel)
			r.Delete("/models/{id}", a.deleteModel)
			r.Get("/agents", a.listAgents)
			r.Put("/agents/{id}/model", a.bindAgent)
			r.Delete("/agents/{id}/model", a.unbindAgent)
		})
		r.Group(func(r chi.Router) {
			r.Use(a.requireFlag(FlagRuntimeLimits))
			r.Get("/runtimes", a.listRuntimes)
			r.Put("/runtimes/{id}/limit", a.setLimit)
			r.Delete("/runtimes/{id}/limit", a.clearLimit)
		})
	})
}

func (a *API) requireFlag(key string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !enabled(r.Context(), a.Flags, key) {
				respondError(w, http.StatusNotFound, "feature is disabled")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func respondError(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"error": msg})
}

// scope returns the workspace resolved by the membership middleware.
func scope(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	id, err := util.ParseUUID(middleware.WorkspaceIDFromContext(r.Context()))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid workspace")
		return id, false
	}
	return id, true
}

func pathID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	id, err := util.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid id")
		return id, false
	}
	return id, true
}

func (a *API) getConfig(w http.ResponseWriter, r *http.Request) {
	respond(w, http.StatusOK, map[string]bool{
		"model_gateway":        enabled(r.Context(), a.Flags, FlagModelGateway),
		"runtime_limits":       enabled(r.Context(), a.Flags, FlagRuntimeLimits),
		"guardrails":           enabled(r.Context(), a.Flags, FlagGuardrails),
		"versions":             enabled(r.Context(), a.Flags, FlagVersions),
		"flows":                enabled(r.Context(), a.Flags, FlagFlows),
		"clients":              enabled(r.Context(), a.Flags, FlagClients),
		"client_approval":      enabled(r.Context(), a.Flags, FlagClientApproval),
		"client_approval_send": enabled(r.Context(), a.Flags, FlagClientApproval) && a.Hermes != nil,
	})
}

const modelColumns = `id::text, display_name, provider, gateway_id, tool_calling, anthropic_format, context_window, cost_input, cost_output, is_local`

func scanModel(row pgx.Row) (Model, error) {
	var m Model
	err := row.Scan(&m.ID, &m.DisplayName, &m.Provider, &m.GatewayID, &m.ToolCalling, &m.AnthropicFormat, &m.ContextWindow, &m.CostInput, &m.CostOutput, &m.IsLocal)
	return m, err
}

func (a *API) models(ctx context.Context, ws pgtype.UUID) ([]Model, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+modelColumns+` FROM ext_model WHERE workspace_id = $1 ORDER BY display_name`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Model{}
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *API) listModels(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	out, err := a.models(r.Context(), ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list models")
		return
	}
	respond(w, http.StatusOK, out)
}

// saveModel creates (POST) or replaces (PUT) a catalog entry.
func (a *API) saveModel(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var in Model
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.DisplayName, in.Provider, in.GatewayID = strings.TrimSpace(in.DisplayName), strings.TrimSpace(in.Provider), strings.TrimSpace(in.GatewayID)
	if in.DisplayName == "" || in.Provider == "" || in.GatewayID == "" {
		respondError(w, http.StatusBadRequest, "display_name, provider and gateway_id are required")
		return
	}
	if in.ContextWindow < 0 || in.CostInput < 0 || in.CostOutput < 0 {
		respondError(w, http.StatusBadRequest, "context_window and costs must not be negative")
		return
	}
	args := []any{ws, in.DisplayName, in.Provider, in.GatewayID, in.ToolCalling, in.AnthropicFormat, in.ContextWindow, in.CostInput, in.CostOutput, in.IsLocal}
	status := http.StatusCreated
	query := `INSERT INTO ext_model (workspace_id, display_name, provider, gateway_id, tool_calling, anthropic_format, context_window, cost_input, cost_output, is_local)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING ` + modelColumns
	if r.Method == http.MethodPut {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		status = http.StatusOK
		args = append(args, id)
		query = `UPDATE ext_model SET display_name = $2, provider = $3, gateway_id = $4, tool_calling = $5, anthropic_format = $6,
			context_window = $7, cost_input = $8, cost_output = $9, is_local = $10, updated_at = now()
			WHERE workspace_id = $1 AND id = $11 RETURNING ` + modelColumns
	}
	m, err := scanModel(a.DB.QueryRow(r.Context(), query, args...))
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "model not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		respondError(w, http.StatusConflict, "a model with this gateway_id already exists")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save model")
	default:
		respond(w, status, m)
	}
}

func (a *API) deleteModel(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var inUse bool
	if err := a.DB.QueryRow(r.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM ext_agent_model b JOIN agent ag ON ag.id = b.agent_id
			WHERE b.workspace_id = $1 AND (b.model_id = $2 OR b.fallback_model_id = $2))`, ws, id,
	).Scan(&inUse); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to check model usage")
		return
	}
	if inUse {
		respondError(w, http.StatusConflict, "model is assigned to at least one agent")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `DELETE FROM ext_model WHERE workspace_id = $1 AND id = $2`, ws, id)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete model")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "model not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) listAgents(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	models, err := a.models(r.Context(), ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list models")
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT ag.id::text, ag.name, COALESCE(rt.provider, ''), b.model_id::text, b.fallback_model_id::text
		FROM agent ag
		LEFT JOIN agent_runtime rt ON rt.id = ag.runtime_id
		LEFT JOIN ext_agent_model b ON b.agent_id = ag.id AND b.workspace_id = ag.workspace_id
		WHERE ag.workspace_id = $1 AND ag.archived_at IS NULL
		ORDER BY ag.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}
	defer rows.Close()
	out := []AgentBinding{}
	for rows.Next() {
		var b AgentBinding
		if err := rows.Scan(&b.ID, &b.Name, &b.Harness, &b.ModelID, &b.FallbackModelID); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to read agents")
			return
		}
		b.CompatibleModelIDs = []string{}
		for _, m := range models {
			if compatible(b.Harness, m.ToolCalling, m.AnthropicFormat) {
				b.CompatibleModelIDs = append(b.CompatibleModelIDs, m.ID)
			}
		}
		out = append(out, b)
	}
	if rows.Err() != nil {
		respondError(w, http.StatusInternalServerError, "failed to read agents")
		return
	}
	respond(w, http.StatusOK, out)
}

func (a *API) bindAgent(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	agentID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ModelID         string  `json:"model_id"`
		FallbackModelID *string `json:"fallback_model_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var harness string
	err := a.DB.QueryRow(r.Context(), `
		SELECT COALESCE(rt.provider, '') FROM agent ag
		LEFT JOIN agent_runtime rt ON rt.id = ag.runtime_id
		WHERE ag.id = $1 AND ag.workspace_id = $2`, agentID, ws).Scan(&harness)
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "agent not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load agent")
		return
	}
	// Both the primary and the optional fallback must belong to this
	// workspace and be usable by the agent's harness (RF-04).
	check := func(raw string) (pgtype.UUID, bool) {
		id, err := util.ParseUUID(raw)
		if err != nil {
			respondError(w, http.StatusBadRequest, "invalid model id")
			return id, false
		}
		var tools, anthropic bool
		err = a.DB.QueryRow(r.Context(), `SELECT tool_calling, anthropic_format FROM ext_model WHERE id = $1 AND workspace_id = $2`, id, ws).Scan(&tools, &anthropic)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			respondError(w, http.StatusNotFound, "model not found")
		case err != nil:
			respondError(w, http.StatusInternalServerError, "failed to load model")
		case !compatible(harness, tools, anthropic):
			respondError(w, http.StatusUnprocessableEntity, "model is not compatible with this agent's harness")
		default:
			return id, true
		}
		return id, false
	}
	modelID, ok := check(in.ModelID)
	if !ok {
		return
	}
	var fallbackID pgtype.UUID
	if in.FallbackModelID != nil {
		if fallbackID, ok = check(*in.FallbackModelID); !ok {
			return
		}
	}
	if _, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_agent_model (agent_id, workspace_id, model_id, fallback_model_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (agent_id) DO UPDATE SET model_id = EXCLUDED.model_id, fallback_model_id = EXCLUDED.fallback_model_id, updated_at = now()`,
		agentID, ws, modelID, fallbackID); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save agent model")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) unbindAgent(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_agent_model WHERE agent_id = $1 AND workspace_id = $2`, id, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to clear agent model")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listRuntimes(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT rt.id::text, rt.name, l.max_parallel
		FROM agent_runtime rt
		LEFT JOIN ext_runtime_limit l ON l.runtime_id = rt.id AND l.workspace_id = rt.workspace_id
		WHERE rt.workspace_id = $1 ORDER BY rt.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list runtimes")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (RuntimeLimit, error) {
		var l RuntimeLimit
		err := row.Scan(&l.ID, &l.Name, &l.MaxParallel)
		return l, err
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read runtimes")
		return
	}
	if out == nil {
		out = []RuntimeLimit{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) setLimit(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		MaxParallel int32 `json:"max_parallel"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.MaxParallel < 1 || in.MaxParallel > 1000 {
		respondError(w, http.StatusBadRequest, "max_parallel must be an integer between 1 and 1000")
		return
	}
	// INSERT ... SELECT doubles as the ownership check for the runtime.
	tag, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_runtime_limit (runtime_id, workspace_id, max_parallel)
		SELECT id, workspace_id, $3 FROM agent_runtime WHERE id = $1 AND workspace_id = $2
		ON CONFLICT (runtime_id) DO UPDATE SET max_parallel = EXCLUDED.max_parallel, updated_at = now()`,
		id, ws, in.MaxParallel)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save limit")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "runtime not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) clearLimit(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_runtime_limit WHERE runtime_id = $1 AND workspace_id = $2`, id, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to clear limit")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
