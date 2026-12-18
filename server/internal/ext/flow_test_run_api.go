// Step-by-step test runs of a flow draft. A test run stores the graph being
// edited, executes one node and pauses, so the author can inspect the output,
// adjust the node and run it again. Agents run for real.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

// validateForTest reports why a draft cannot be test-run. It is looser than
// Validate: an unfinished flow (no output node, loose nodes, open ends) is
// exactly what someone wants to try, so only what is reachable from the
// trigger has to be configured. Messages are shown to the user, in pt-BR.
func (g FlowGraph) validateForTest() error {
	seen := map[string]bool{}
	triggers := 0
	for _, n := range g.Nodes {
		if !nodeIDPattern.MatchString(n.ID) {
			return fmt.Errorf("o identificador %q só pode ter letras minúsculas, números, _ e -", n.ID)
		}
		if seen[n.ID] {
			return fmt.Errorf("há mais de um nó com o identificador %q", n.ID)
		}
		seen[n.ID] = true
		if n.Type == NodeTrigger {
			triggers++
		}
	}
	if triggers != 1 {
		return errors.New("o fluxo precisa de exatamente um gatilho")
	}
	out := map[[2]string]bool{}
	for _, e := range g.Edges {
		if !seen[e.Source] || !seen[e.Target] {
			return errors.New("há uma conexão apontando para um nó que não existe")
		}
		key := [2]string{e.Source, e.Handle}
		if out[key] {
			return fmt.Errorf("o nó %q tem duas conexões na mesma saída; ramos paralelos ainda não são suportados", e.Source)
		}
		out[key] = true
	}
	// Depth-first from the trigger; 1 = on the stack, 2 = done.
	state := map[string]int{}
	var visit func(id string) bool
	visit = func(id string) bool {
		if state[id] != 0 {
			return state[id] == 2
		}
		state[id] = 1
		for _, e := range g.Edges {
			if e.Source == id && !visit(e.Target) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	if !visit(g.trigger()) {
		return errors.New("o fluxo tem um ciclo")
	}
	for _, n := range g.Nodes {
		if state[n.ID] == 0 {
			continue
		}
		switch n.Type {
		case NodeTrigger, NodeApproval, NodeOutput:
		case NodeAgent:
			if n.AgentID == "" {
				return fmt.Errorf("escolha o agente do nó %q", n.ID)
			}
			if strings.TrimSpace(n.Prompt) == "" {
				return fmt.Errorf("escreva a instrução do nó %q", n.ID)
			}
		case NodeCondition:
			if strings.TrimSpace(n.Field) == "" || !conditionOperators[n.Operator] {
				return fmt.Errorf("configure o campo e o operador da condição %q", n.ID)
			}
		case NodeCommentChildren:
			if err := g.checkCommentChildren(n); err != nil {
				return err
			}
		default:
			return fmt.Errorf("tipo de nó desconhecido: %q", n.Type)
		}
	}
	return nil
}

// checkTestGraph validates a draft received from the editor, including that
// every agent it names belongs to the workspace: the graph comes from the
// client and the engine will assign issues to those agents.
func (a *API) checkTestGraph(ctx context.Context, w http.ResponseWriter, ws pgtype.UUID, g FlowGraph) ([]byte, bool) {
	if err := g.validateForTest(); err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return nil, false
	}
	for _, n := range g.Nodes {
		if (n.Type != NodeAgent && n.Type != NodeCommentChildren) || n.AgentID == "" {
			continue
		}
		agentID, err := util.ParseUUID(n.AgentID)
		var exists bool
		if err == nil {
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agent WHERE id = $1 AND workspace_id = $2 AND archived_at IS NULL)`, agentID, ws).Scan(&exists); err != nil {
				respondError(w, http.StatusInternalServerError, "failed to check agents")
				return nil, false
			}
		}
		if !exists {
			respondError(w, http.StatusUnprocessableEntity, "o agente do nó \""+n.ID+"\" não existe mais neste workspace")
			return nil, false
		}
	}
	raw, err := json.Marshal(g)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid graph")
		return nil, false
	}
	return raw, true
}

// startTestRun creates a run of the graph in the request. The engine completes
// the trigger on its next tick and pauses before the first real node.
func (a *API) startTestRun(w http.ResponseWriter, r *http.Request) {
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
		Input map[string]any `json:"input"`
		Graph FlowGraph      `json:"graph"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || in.Input == nil {
		respondError(w, http.StatusBadRequest, "a JSON object input and a graph are required")
		return
	}
	graph, ok := a.checkTestGraph(r.Context(), w, ws, in.Graph)
	if !ok {
		return
	}
	input, err := json.Marshal(in.Input)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid input")
		return
	}
	var runID string
	err = a.DB.QueryRow(r.Context(), `
		INSERT INTO ext_flow_run (workspace_id, flow_id, graph, step_mode, status, trigger, current_node, input, created_by)
		SELECT workspace_id, id, $3, TRUE, 'running', 'test', $4, $5, $6 FROM ext_flow WHERE workspace_id = $1 AND id = $2
		RETURNING id::text`, ws, id, graph, in.Graph.trigger(), input, user).Scan(&runID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "flow not found")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to start test run")
	default:
		respond(w, http.StatusAccepted, map[string]string{"id": runID})
	}
}

// stepTestRun resumes a paused test run with the graph as it is in the editor
// now. With until_end it stops pausing between nodes.
func (a *API) stepTestRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Graph    FlowGraph `json:"graph"`
		UntilEnd bool      `json:"until_end"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	graph, ok := a.checkTestGraph(r.Context(), w, ws, in.Graph)
	if !ok {
		return
	}
	ids := make([]string, len(in.Graph.Nodes))
	for i, n := range in.Graph.Nodes {
		ids[i] = n.ID
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_flow_run SET status = 'running', graph = $3, step_mode = $4
		WHERE workspace_id = $1 AND id = $2 AND graph IS NOT NULL AND status = 'paused' AND current_node = ANY($5)`,
		ws, id, graph, !in.UntilEnd, ids)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to resume test run")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusConflict, "este teste não está pausado, ou o próximo nó foi removido ou renomeado: comece o teste de novo")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// rerunTestNode runs one node of a test run again. Its previous result and the
// results of every node that ran after it are discarded; earlier ones are kept.
func (a *API) rerunTestNode(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Graph  FlowGraph `json:"graph"`
		NodeID string    `json:"node_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil || in.NodeID == "" {
		respondError(w, http.StatusBadRequest, "node_id and a graph are required")
		return
	}
	if _, ok := in.Graph.node(in.NodeID); !ok {
		respondError(w, http.StatusConflict, "este nó não existe mais no fluxo: comece o teste de novo")
		return
	}
	graph, ok := a.checkTestGraph(r.Context(), w, ws, in.Graph)
	if !ok {
		return
	}
	// One statement: resetting the run and dropping the stale results must not
	// be observable separately by the engine.
	var updated int
	err := a.DB.QueryRow(r.Context(), `
		WITH run AS (
		  UPDATE ext_flow_run r
		  SET status = 'running', step_mode = TRUE, graph = $3, current_node = $4, error = '', output = NULL, completed_at = NULL
		  WHERE r.workspace_id = $1 AND r.id = $2 AND r.graph IS NOT NULL
		    AND r.status IN ('paused', 'completed', 'failed')
		    AND EXISTS (SELECT 1 FROM ext_flow_node_run n WHERE n.run_id = r.id AND n.node_id = $4)
		  RETURNING r.id),
		stale AS (
		  DELETE FROM ext_flow_node_run n USING run
		  WHERE n.run_id = run.id
		    AND n.started_at >= (SELECT started_at FROM ext_flow_node_run WHERE run_id = run.id AND node_id = $4))
		SELECT count(*) FROM run`, ws, id, graph, in.NodeID).Scan(&updated)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to rerun node")
	case updated == 0:
		respondError(w, http.StatusConflict, "espere o nó atual terminar antes de rodar de novo")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
