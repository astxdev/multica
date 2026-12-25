// Stopping one node of a run and running it again. A rerun adopts the version
// published now, so that fixing a node (a wrong address, say) and publishing
// takes effect without starting the whole run over.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// stoppedByUser marks the step a person stopped; stopCancelledRun keeps it
// instead of blaming another branch.
const stoppedByUser = "parado por você"

// stopFlowNode interrupts a running or waiting node. The run fails there, and
// the executor's next tick cancels the agent task, the loop items and the
// sub-flows of every open step. No failure e-mail: the person asked for it.
func (a *API) stopFlowNode(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		NodeID string `json:"node_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.NodeID == "" {
		respondError(w, http.StatusBadRequest, "node_id is required")
		return
	}
	// One statement: the run row is the lock the executor takes.
	var stopped int
	err := a.DB.QueryRow(r.Context(), `
		WITH run AS (
		  UPDATE ext_flow_run r SET status = 'failed', error = $4::text || ' no nó ' || $3::text, current_node = $3,
		    active_nodes = '{}', completed_at = now(), notify_for = now(), notify_done = TRUE
		  WHERE r.workspace_id = $1 AND r.id = $2 AND r.parent_run_id IS NULL AND r.status IN ('running', 'waiting_approval')
		    AND EXISTS (SELECT 1 FROM ext_flow_node_run n WHERE n.run_id = r.id AND n.node_id = $3 AND n.status IN ('running', 'waiting_approval'))
		  RETURNING r.id),
		node AS (
		  UPDATE ext_flow_node_run n SET error = $4 FROM run WHERE n.run_id = run.id AND n.node_id = $3)
		SELECT count(*) FROM run`, ws, id, in.NodeID, stoppedByUser).Scan(&stopped)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to stop node")
	case stopped == 0:
		respondError(w, http.StatusConflict, "este nó não está mais rodando")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// rerunError is a refusal whose message is shown to the user.
type rerunError string

func (e rerunError) Error() string { return string(e) }

// retryFlowRun re-runs what failed or was interrupted in a failed run, keeping
// the outputs of the steps that finished. With node_id it also works on a
// completed or cancelled run: a node that had completed runs again together
// with everything after it.
func (a *API) retryFlowRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		NodeID string `json:"node_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	err := a.reopenRun(r.Context(), ws, id, in.NodeID)
	var refusal rerunError
	switch {
	case errors.As(err, &refusal):
		respondError(w, http.StatusConflict, refusal.Error())
	case err != nil:
		logFlowError("flows: rerun failed", err)
		respondError(w, http.StatusInternalServerError, "failed to retry run")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) reopenRun(ctx context.Context, ws, id pgtype.UUID, nodeID string) error {
	// The API is handed the pool; db.DBTX just does not declare transactions.
	pool, ok := a.DB.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return errors.New("database does not support transactions")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var flowID pgtype.UUID
	var status string
	var test bool
	var graphRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT r.flow_id, r.status, r.graph IS NOT NULL, COALESCE(r.graph, v.graph)
		FROM ext_flow_run r LEFT JOIN ext_flow_version v ON v.id = r.version_id
		WHERE r.workspace_id = $1 AND r.id = $2 AND r.parent_run_id IS NULL
		FOR UPDATE OF r`, ws, id).Scan(&flowID, &status, &test, &graphRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return rerunError("execução não encontrada")
	}
	if err != nil {
		return err
	}
	allowed := status == "failed" || (nodeID != "" && (status == "completed" || status == "cancelled"))
	if !allowed {
		return rerunError("só é possível tentar de novo uma execução que falhou, depois que os outros ramos pararem")
	}
	// Open steps and child runs still belong to the executor, which is stopping
	// their tasks.
	var busy bool
	err = tx.QueryRow(ctx, `
		WITH RECURSIVE below AS (
		  SELECT id, status FROM ext_flow_run WHERE parent_run_id = $1
		  UNION ALL
		  SELECT c.id, c.status FROM ext_flow_run c JOIN below ON c.parent_run_id = below.id)
		SELECT EXISTS (SELECT 1 FROM below WHERE status IN ('running', 'waiting_approval'))
		  OR EXISTS (SELECT 1 FROM ext_flow_node_run n
		    WHERE (n.run_id = $1 OR n.run_id IN (SELECT id FROM below)) AND n.status IN ('running', 'waiting_approval'))`, id).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return rerunError("ainda estou parando esta execução: tente de novo em alguns segundos")
	}

	// A test keeps the graph it carries; a real run moves to what is published.
	if !test {
		published, version, err := publishedGraph(ctx, tx, ws, flowID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			fits, err := stepsFit(ctx, tx, id, published.outer())
			if err != nil {
				return err
			}
			if !fits {
				return rerunError("o fluxo publicado mudou demais (há nós removidos ou renomeados): inicie uma execução nova")
			}
			if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET version_id = $2 WHERE id = $1`, id, version); err != nil {
				return err
			}
			if graphRaw, err = json.Marshal(published); err != nil {
				return err
			}
		}
	}
	var graph FlowGraph
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return err
	}

	if nodeID != "" {
		var step string
		err := tx.QueryRow(ctx, `SELECT status FROM ext_flow_node_run WHERE run_id = $1 AND node_id = $2`, id, nodeID).Scan(&step)
		if errors.Is(err, pgx.ErrNoRows) || step == stepSkipped {
			return rerunError("este nó não rodou nesta execução")
		}
		if err != nil {
			return err
		}
		// A failed or interrupted node is reopened below, keeping the finished
		// items of its loop; a completed one is redone from scratch.
		if step == stepCompleted {
			if test {
				return rerunError("use “Rodar de novo” do teste passo a passo")
			}
			if err := discardFrom(ctx, tx, id, graph.outer(), nodeID); err != nil {
				return err
			}
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'running', error = '', output = NULL, completed_at = NULL WHERE id = $1`, id); err != nil {
		return err
	}
	// A failed loop or sub-flow step is reopened instead of deleted, all the way
	// down, so what had finished is kept.
	rows, err := tx.Query(ctx, `
		WITH RECURSIVE tree AS (
		  SELECT $1::uuid AS id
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
		    AND NOT EXISTS (SELECT 1 FROM ext_flow_run c WHERE c.parent_step_id = n.id))
		UPDATE ext_flow_run c SET status = 'running', error = '', completed_at = NULL
		FROM tree WHERE c.id = tree.id AND c.parent_run_id IS NOT NULL
		RETURNING c.id, c.flow_id, c.trigger, c.current_node`, id)
	if err != nil {
		return err
	}
	type child struct {
		ID, FlowID    pgtype.UUID
		Trigger, Node string
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return err
	}
	if !test {
		for _, c := range children {
			if err := adoptPublished(ctx, tx, ws, graph, c.ID, c.FlowID, c.Trigger, c.Node); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// adoptPublished moves a reopened child run to the current definition: the body
// of its loop, or the published version of the flow it called. A child whose
// finished steps no longer fit keeps the definition it had.
func adoptPublished(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, parent FlowGraph, runID, flowID pgtype.UUID, trigger, node string) error {
	switch trigger {
	case triggerLoop:
		// current_node of a loop item moves as it runs, so the loop is read from
		// the step that created it.
		var loopID string
		if err := tx.QueryRow(ctx, `SELECT s.node_id FROM ext_flow_run c JOIN ext_flow_node_run s ON s.id = c.parent_step_id WHERE c.id = $1`, runID).Scan(&loopID); err != nil {
			return err
		}
		if n, ok := parent.node(loopID); !ok || n.Type != NodeLoop {
			return nil // a loop inside a called flow keeps its body
		}
		inner := parent.inner(loopID)
		if fits, err := stepsFit(ctx, tx, runID, inner); err != nil || !fits {
			return err
		}
		raw, err := json.Marshal(inner)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ext_flow_run SET graph = $2 WHERE id = $1`, runID, raw)
		return err
	case triggerSubflow:
		graph, version, err := publishedGraph(ctx, tx, ws, flowID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if fits, err := stepsFit(ctx, tx, runID, graph.outer()); err != nil || !fits {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ext_flow_run SET version_id = $2 WHERE id = $1`, runID, version)
		return err
	}
	return nil
}

func publishedGraph(ctx context.Context, tx pgx.Tx, ws, flowID pgtype.UUID) (graph FlowGraph, version pgtype.UUID, err error) {
	var raw []byte
	err = tx.QueryRow(ctx, `
		SELECT v.id, v.graph FROM ext_service s JOIN ext_flow_version v ON v.id = s.version_id
		WHERE s.workspace_id = $1 AND s.flow_id = $2`, ws, flowID).Scan(&version, &raw)
	if err != nil {
		return graph, version, err
	}
	err = json.Unmarshal(raw, &graph)
	return graph, version, err
}

// stepsFit reports whether every step a run recorded still has its node.
func stepsFit(ctx context.Context, tx pgx.Tx, runID pgtype.UUID, g FlowGraph) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT node_id FROM ext_flow_node_run WHERE run_id = $1`, runID)
	if err != nil {
		return false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if _, ok := g.node(id); !ok {
			return false, nil
		}
	}
	return true, nil
}

// discardFrom drops the results of a node and of everything after it, with the
// loop items and sub-flows they created.
func discardFrom(ctx context.Context, tx pgx.Tx, runID pgtype.UUID, g FlowGraph, nodeID string) error {
	nodes := []string{}
	for id := range g.descendants(nodeID) {
		nodes = append(nodes, id)
	}
	_, err := tx.Exec(ctx, `
		WITH RECURSIVE items AS (
		  SELECT c.id FROM ext_flow_run c JOIN ext_flow_node_run n ON n.id = c.parent_step_id
		  WHERE n.run_id = $1 AND n.node_id = ANY($2)
		  UNION ALL
		  SELECT c.id FROM ext_flow_run c JOIN items ON c.parent_run_id = items.id),
		item_steps AS (DELETE FROM ext_flow_node_run n USING items WHERE n.run_id = items.id),
		item_runs AS (DELETE FROM ext_flow_run c USING items WHERE c.id = items.id)
		DELETE FROM ext_flow_node_run WHERE run_id = $1 AND node_id = ANY($2)`, runID, nodes)
	return err
}
