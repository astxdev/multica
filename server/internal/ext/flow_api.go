// HTTP API for flows (RF-24 to RF-29). Management routes are mounted under
// /api/ext behind the owner/admin and human-actor guards; the webhook route is
// public and authenticated by its token.
package ext

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

func (a *API) mountFlows(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagFlows))
		r.Get("/flow-credentials", a.listCredentials)
		r.Post("/flow-credentials", a.createCredential)
		r.Delete("/flow-credentials/{id}", a.deleteCredential)
		r.Get("/flows", a.listFlows)
		r.Post("/flows", a.createFlow)
		r.Get("/flows/{id}", a.getFlow)
		r.Put("/flows/{id}", a.updateFlow)
		r.Delete("/flows/{id}", a.deleteFlow)
		r.Post("/flows/{id}/publish", a.publishFlow)
		r.Put("/flows/{id}/service", a.updateService)
		r.Put("/flows/{id}/notifications", a.updateNotifications)
		r.Post("/flows/{id}/service/webhook", a.rotateWebhook)
		r.Get("/flows/{id}/runs", a.listFlowRuns)
		r.Post("/flows/{id}/runs", a.startFlowRun)
		r.Get("/flow-runs/{id}", a.getFlowRun)
		r.Post("/flow-runs/{id}/decision", a.decideFlowRun)
		r.Post("/flow-runs/{id}/retry", a.retryFlowRun)
		r.Post("/flow-runs/{id}/cancel", a.cancelFlowRun)
		r.Post("/flows/{id}/test-runs", a.startTestRun)
		r.Post("/flow-runs/{id}/step", a.stepTestRun)
		r.Post("/flow-runs/{id}/rerun", a.rerunTestNode)
	})
}

// FlowService is the published, triggerable side of a flow.
type FlowService struct {
	Version    int        `json:"version"`
	Active     bool       `json:"active"`
	HasWebhook bool       `json:"has_webhook"`
	Cron       string     `json:"cron"`
	Timezone   string     `json:"timezone"`
	NextRunAt  *time.Time `json:"next_run_at"`
}

// Flow is a flow with its draft and, once published, its service.
type Flow struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Draft   json.RawMessage `json:"draft"`
	Service *FlowService    `json:"service"`
	Notify  json.RawMessage `json:"notify"`
}

const flowSelect = `
	SELECT f.id::text, f.name, f.draft,
	  CASE WHEN s.flow_id IS NULL THEN NULL ELSE jsonb_build_object(
	    'version', v.version, 'active', s.active, 'has_webhook', s.webhook_token_hash IS NOT NULL,
	    'cron', COALESCE(s.cron, ''), 'timezone', s.timezone, 'next_run_at', s.next_run_at) END,
	  jsonb_build_object('on_success', f.notify_on_success, 'on_failure', f.notify_on_failure,
	    'recipient_ids', to_jsonb(f.notify_recipients))
	FROM ext_flow f
	LEFT JOIN ext_service s ON s.flow_id = f.id
	LEFT JOIN ext_flow_version v ON v.id = s.version_id
	WHERE f.workspace_id = $1`

func scanFlow(row pgx.Row) (Flow, error) {
	var f Flow
	var draft, service, notify []byte
	if err := row.Scan(&f.ID, &f.Name, &draft, &service, &notify); err != nil {
		return f, err
	}
	f.Draft, f.Notify = draft, notify
	if service != nil {
		if err := json.Unmarshal(service, &f.Service); err != nil {
			return f, err
		}
	}
	return f, nil
}

func (a *API) listFlows(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), flowSelect+` ORDER BY f.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list flows")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Flow, error) { return scanFlow(row) })
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read flows")
		return
	}
	if out == nil {
		out = []Flow{}
	}
	respond(w, http.StatusOK, out)
}

func userID(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	id, err := util.ParseUUID(r.Header.Get("X-User-ID"))
	if err != nil {
		respondError(w, http.StatusUnauthorized, "missing user")
		return id, false
	}
	return id, true
}

func (a *API) createFlow(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" {
		respondError(w, http.StatusBadRequest, "name is required")
		return
	}
	var id string
	if err := a.DB.QueryRow(r.Context(), `
		INSERT INTO ext_flow (workspace_id, name, draft, created_by)
		VALUES ($1, $2, '{"nodes":[{"id":"inicio","type":"trigger","position":{"x":0,"y":0}}],"edges":[]}', $3)
		RETURNING id::text`, ws, strings.TrimSpace(in.Name), user).Scan(&id); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to create flow")
		return
	}
	respond(w, http.StatusCreated, map[string]string{"id": id})
}

func (a *API) getFlow(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	flow, err := scanFlow(a.DB.QueryRow(r.Context(), flowSelect+` AND f.id = $2`, ws, id))
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "flow not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load flow")
		return
	}
	var agents []byte
	if err := a.DB.QueryRow(r.Context(), `
		SELECT COALESCE(jsonb_agg(jsonb_build_object('id', ag.id, 'name', ag.name,
		  'input_schema', p.input_schema, 'output_schema', p.output_schema) ORDER BY ag.name), '[]')
		FROM agent ag
		LEFT JOIN ext_agent_profile p ON p.agent_id = ag.id AND p.workspace_id = ag.workspace_id
		WHERE ag.workspace_id = $1 AND ag.archived_at IS NULL`, ws).Scan(&agents); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}
	respond(w, http.StatusOK, map[string]any{"flow": flow, "agents": json.RawMessage(agents)})
}

func (a *API) updateFlow(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name  string    `json:"name"`
		Draft FlowGraph `json:"draft"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" {
		respondError(w, http.StatusBadRequest, "name and a valid draft are required")
		return
	}
	// A draft may be incomplete; it is only validated on publish.
	draft, err := json.Marshal(in.Draft)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid draft")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `UPDATE ext_flow SET name = $3, draft = $4, updated_at = now() WHERE workspace_id = $1 AND id = $2`, ws, id, strings.TrimSpace(in.Name), draft)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save flow")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "flow not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) deleteFlow(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// One statement, so the flow and everything hanging off it go together.
	var deleted int
	err := a.DB.QueryRow(r.Context(), `
		WITH RECURSIVE f AS (DELETE FROM ext_flow WHERE workspace_id = $1 AND id = $2 RETURNING id),
		     s AS (DELETE FROM ext_service WHERE flow_id IN (SELECT id FROM f)),
		     v AS (DELETE FROM ext_flow_version WHERE flow_id IN (SELECT id FROM f)),
		     d AS (
		       -- Its runs, and the runs of other flows that those created.
		       SELECT id FROM ext_flow_run WHERE flow_id IN (SELECT id FROM f)
		       UNION
		       SELECT c.id FROM ext_flow_run c JOIN d ON c.parent_run_id = d.id),
		     r AS (DELETE FROM ext_flow_run WHERE id IN (SELECT id FROM d) RETURNING id),
		     n AS (DELETE FROM ext_flow_node_run WHERE run_id IN (SELECT id FROM r))
		SELECT count(*) FROM f`, ws, id).Scan(&deleted)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete flow")
	case deleted == 0:
		respondError(w, http.StatusNotFound, "flow not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// publishFlow freezes the draft as a new version and points the service at it.
func (a *API) publishFlow(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var raw []byte
	err := a.DB.QueryRow(r.Context(), `SELECT draft FROM ext_flow WHERE workspace_id = $1 AND id = $2`, ws, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "flow not found")
		return
	}
	var graph FlowGraph
	if err != nil || json.Unmarshal(raw, &graph) != nil {
		respondError(w, http.StatusInternalServerError, "failed to load flow")
		return
	}
	if err := graph.Validate(); err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	for _, n := range graph.Nodes {
		if n.Type != NodeAgent && n.Type != NodeCommentChildren {
			continue
		}
		agentID, err := util.ParseUUID(n.AgentID)
		var exists bool
		if err == nil {
			err = a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM agent WHERE id = $1 AND workspace_id = $2 AND archived_at IS NULL)`, agentID, ws).Scan(&exists)
		}
		if err != nil || !exists {
			respondError(w, http.StatusUnprocessableEntity, "o agente do nó \""+n.ID+"\" não existe mais neste workspace")
			return
		}
	}
	tag, err := a.DB.Exec(r.Context(), `
		WITH v AS (
		  INSERT INTO ext_flow_version (workspace_id, flow_id, version, graph, created_by)
		  SELECT $1, $2, COALESCE((SELECT max(version) FROM ext_flow_version WHERE flow_id = $2), 0) + 1, $3, $4
		  RETURNING id)
		INSERT INTO ext_service (flow_id, workspace_id, version_id, updated_by)
		SELECT $2, $1, v.id, $4 FROM v
		ON CONFLICT (flow_id) DO UPDATE SET version_id = EXCLUDED.version_id, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		ws, id, raw, user)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		respondError(w, http.StatusConflict, "another version was published at the same time, try again")
	case err != nil || tag.RowsAffected() == 0:
		respondError(w, http.StatusInternalServerError, "failed to publish flow")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) updateService(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Active   bool   `json:"active"`
		Cron     string `json:"cron"`
		Timezone string `json:"timezone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.Timezone == "" {
		in.Timezone = "America/Sao_Paulo"
	}
	var cron *string
	var next *time.Time
	if c := strings.TrimSpace(in.Cron); c != "" {
		t, err := a.NextRun(c, in.Timezone)
		if err != nil {
			respondError(w, http.StatusUnprocessableEntity, "agenda inválida: "+err.Error())
			return
		}
		cron, next = &c, &t
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_service SET active = $3, cron = $4, timezone = $5, next_run_at = $6, updated_by = $7, updated_at = now()
		WHERE workspace_id = $1 AND flow_id = $2`, ws, id, in.Active, cron, in.Timezone, next, user)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save service")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusConflict, "publique o fluxo antes de configurar os gatilhos")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// rotateWebhook issues a new webhook token. Only its hash is stored, so the
// token is returned exactly once and the previous URL stops working.
func (a *API) rotateWebhook(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to generate token")
		return
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	tag, err := a.DB.Exec(r.Context(), `UPDATE ext_service SET webhook_token_hash = $3 WHERE workspace_id = $1 AND flow_id = $2`, ws, id, hashToken(token))
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save webhook")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusConflict, "publique o fluxo antes de criar um webhook")
	default:
		respond(w, http.StatusOK, map[string]string{"path": "/api/ext-hooks/" + token})
	}
}

// readRunInput accepts an empty body or a JSON object.
func readRunInput(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		respondError(w, http.StatusRequestEntityTooLarge, "input is too large")
		return nil, false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []byte(`{}`), true
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		respondError(w, http.StatusBadRequest, "input must be a JSON object")
		return nil, false
	}
	return raw, true
}

func (a *API) startFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	input, ok := readRunInput(w, r)
	if !ok {
		return
	}
	var owned bool
	if err := a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM ext_service WHERE workspace_id = $1 AND flow_id = $2 AND active)`, ws, id).Scan(&owned); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load service")
		return
	}
	if !owned {
		respondError(w, http.StatusConflict, "o fluxo precisa estar publicado e ativo para rodar")
		return
	}
	runID, err := startServiceRun(r.Context(), a.DB, id, "manual", input)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to start run")
		return
	}
	respond(w, http.StatusAccepted, map[string]string{"id": runID})
}

// Webhook starts a run of the service that owns the token in the path.
func (a *API) Webhook(w http.ResponseWriter, r *http.Request) {
	if !enabled(r.Context(), a.Flags, FlagFlows) {
		respondError(w, http.StatusNotFound, "not found")
		return
	}
	var flowID pgtype.UUID
	err := a.DB.QueryRow(r.Context(), `SELECT flow_id FROM ext_service WHERE webhook_token_hash = $1 AND active`, hashToken(chi.URLParam(r, "token"))).Scan(&flowID)
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load service")
		return
	}
	input, ok := readRunInput(w, r)
	if !ok {
		return
	}
	runID, err := startServiceRun(r.Context(), a.DB, flowID, "webhook", input)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to start run")
		return
	}
	respond(w, http.StatusAccepted, map[string]string{"id": runID})
}

func (a *API) listFlowRuns(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `
		SELECT COALESCE(jsonb_agg(x), '[]') FROM (
		  SELECT id, status, trigger, error, created_at, completed_at FROM ext_flow_run
		  WHERE workspace_id = $1 AND flow_id = $2 AND parent_run_id IS NULL ORDER BY created_at DESC LIMIT 50) x`, ws, id).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list runs")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}

// getFlowRun returns a run with the record of each node (RF-32).
func (a *API) getFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var out []byte
	err := a.DB.QueryRow(r.Context(), `
		SELECT jsonb_build_object('id', r.id, 'status', r.status, 'trigger', r.trigger, 'error', r.error,
		  'current_node', r.current_node, 'active_nodes', r.active_nodes, 'input', r.input, 'output', r.output,
		  'nodes', COALESCE((
		    SELECT jsonb_agg(jsonb_build_object('node_id', n.node_id, 'status', n.status, 'input', n.input, 'output', n.output,
		      'error', n.error, 'issue_id', n.issue_id, 'started_at', n.started_at, 'completed_at', n.completed_at,
		      'models', COALESCE(u.models, ''), 'input_tokens', COALESCE(u.input_tokens, 0),
		      'output_tokens', COALESCE(u.output_tokens, 0), 'cost_usd', u.ticks / 1e10,
		      'iterations', COALESCE((`+loopIterations+`), '[]')) ORDER BY n.started_at)
		    FROM ext_flow_node_run n
		    LEFT JOIN LATERAL (
		      SELECT string_agg(DISTINCT tu.model, ', ') AS models,
		        sum(tu.input_tokens + tu.cache_read_tokens + tu.cache_write_tokens) AS input_tokens,
		        sum(tu.output_tokens) AS output_tokens, sum(tu.cost_usd_ticks) AS ticks
		      FROM agent_task_queue t JOIN task_usage tu ON tu.task_id = t.id
		      WHERE t.issue_id = n.issue_id OR t.issue_id IN (
		        WITH RECURSIVE d AS (
		          SELECT id FROM ext_flow_run WHERE parent_step_id = n.id
		          UNION ALL
		          SELECT c.id FROM ext_flow_run c JOIN d ON c.parent_run_id = d.id)
		        SELECT s.issue_id FROM ext_flow_node_run s JOIN d ON s.run_id = d.id)) u ON true
		    WHERE n.run_id = r.id), '[]'))
		FROM ext_flow_run r WHERE r.workspace_id = $1 AND r.id = $2`, ws, id).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusNotFound, "run not found")
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load run")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}

// decideFlowRun answers one approval node a run is waiting at. Approving lets
// that branch continue; denying ends the run. node_id is required only when
// more than one approval is pending, so older clients keep working.
func (a *API) decideFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Approve *bool  `json:"approve"`
		NodeID  string `json:"node_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.Approve == nil {
		respondError(w, http.StatusBadRequest, "approve must be true or false")
		return
	}
	var pending []string
	err := a.DB.QueryRow(r.Context(), `
		SELECT ARRAY(SELECT n.node_id FROM ext_flow_node_run n WHERE n.run_id = r.id AND n.status = 'waiting_approval')
		FROM ext_flow_run r
		WHERE r.workspace_id = $1 AND r.id = $2 AND r.status IN ('running', 'waiting_approval')`, ws, id).Scan(&pending)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusInternalServerError, "failed to record the decision")
		return
	}
	node := in.NodeID
	if node == "" && len(pending) == 1 {
		node = pending[0]
	}
	switch {
	case len(pending) == 0:
		respondError(w, http.StatusConflict, "esta execução não está aguardando aprovação")
		return
	case node == "":
		respondError(w, http.StatusConflict, "há mais de uma aprovação pendente: atualize o app e escolha qual decidir")
		return
	case !slices.Contains(pending, node):
		respondError(w, http.StatusConflict, "este nó não está aguardando aprovação")
		return
	}

	runStatus, nodeStatus, msg, output := "running", stepCompleted, "", `{"aprovado":true}`
	if !*in.Approve {
		runStatus, nodeStatus, msg, output = "failed", stepFailed, "aprovação negada", "null"
	}
	// One statement: the run row is the lock the executor takes, and the step
	// is only decided if it is still pending.
	var updated int
	err = a.DB.QueryRow(r.Context(), `
		WITH run AS (
		  UPDATE ext_flow_run r SET status = $3, error = $5,
		    current_node = CASE WHEN $3 = 'failed' THEN $7 ELSE r.current_node END,
		    active_nodes = CASE WHEN $3 = 'failed' THEN '{}' ELSE r.active_nodes END,
		    completed_at = CASE WHEN $3 = 'failed' THEN now() END
		  WHERE r.workspace_id = $1 AND r.id = $2 AND r.status IN ('running', 'waiting_approval')
		    AND EXISTS (SELECT 1 FROM ext_flow_node_run n WHERE n.run_id = r.id AND n.node_id = $7 AND n.status = 'waiting_approval')
		  RETURNING r.id),
		node AS (
		  UPDATE ext_flow_node_run n SET status = $4, error = $5, decided_by = $6, output = $8::jsonb, completed_at = now()
		  FROM run WHERE n.run_id = run.id AND n.node_id = $7)
		SELECT count(*) FROM run`, ws, id, runStatus, nodeStatus, msg, user, node, output).Scan(&updated)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to record the decision")
	case updated == 0:
		respondError(w, http.StatusConflict, "este nó não está aguardando aprovação")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// retryFlowRun re-runs what failed or was interrupted in a failed run, keeping
// the outputs of the steps that finished.
func (a *API) retryFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// Open steps and child runs still belong to the executor, which is stopping
	// their tasks. A failed loop or sub-flow step is reopened instead of
	// deleted, all the way down, so what had finished is kept.
	var updated int
	err := a.DB.QueryRow(r.Context(), `
		WITH RECURSIVE run AS (
		  UPDATE ext_flow_run r SET status = 'running', error = '', completed_at = NULL
		  WHERE r.workspace_id = $1 AND r.id = $2 AND r.status = 'failed' AND r.parent_run_id IS NULL
		    AND NOT EXISTS (
		      WITH RECURSIVE below AS (
		        SELECT id, status FROM ext_flow_run WHERE parent_run_id = r.id
		        UNION ALL
		        SELECT c.id, c.status FROM ext_flow_run c JOIN below ON c.parent_run_id = below.id)
		      SELECT 1 FROM below WHERE status IN ('running', 'waiting_approval')
		      UNION ALL
		      SELECT 1 FROM ext_flow_node_run n
		      WHERE (n.run_id = r.id OR n.run_id IN (SELECT id FROM below)) AND n.status IN ('running', 'waiting_approval'))
		  RETURNING r.id),
		tree AS (
		  SELECT id FROM run
		  UNION ALL
		  SELECT c.id FROM tree
		  JOIN ext_flow_run c ON c.parent_run_id = tree.id
		  JOIN ext_flow_node_run s ON s.id = c.parent_step_id
		  WHERE c.status IN ('failed', 'cancelled') AND s.status IN ('failed', 'cancelled')),
		reopened AS (
		  UPDATE ext_flow_node_run n SET status = 'running', error = '', attempt = 0, completed_at = NULL
		  FROM tree WHERE n.run_id = tree.id AND n.status IN ('failed', 'cancelled')
		    AND EXISTS (SELECT 1 FROM ext_flow_run c WHERE c.parent_step_id = n.id)),
		node AS (
		  DELETE FROM ext_flow_node_run n USING tree WHERE n.run_id = tree.id AND n.status IN ('failed', 'cancelled')
		    AND NOT EXISTS (SELECT 1 FROM ext_flow_run c WHERE c.parent_step_id = n.id)),
		children AS (
		  UPDATE ext_flow_run c SET status = 'running', error = '', completed_at = NULL
		  FROM tree WHERE c.id = tree.id AND c.parent_run_id IS NOT NULL)
		SELECT count(*) FROM run`, ws, id).Scan(&updated)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to retry run")
	case updated == 0:
		respondError(w, http.StatusConflict, "só é possível tentar de novo uma execução que falhou, depois que os outros ramos pararem")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) cancelFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_flow_run SET status = 'cancelled', completed_at = now()
		WHERE workspace_id = $1 AND id = $2 AND parent_run_id IS NULL AND status IN ('running', 'paused', 'waiting_approval')`, ws, id)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to cancel run")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusConflict, "a execução já terminou")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
