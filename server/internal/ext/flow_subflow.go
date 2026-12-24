// The sub-flow node, which runs the published version of another flow as a child
// run, and what bounds the runs that other runs create.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

const (
	// Sub-flows and loops may nest, but not without end.
	maxRunDepth = 3
	// maxRunTree bounds the runs one started run may create in total.
	maxRunTree = 500

	triggerLoop    = "loop"
	triggerSubflow = "subflow"
)

// lineageSQL walks up from a run to the one a person or a trigger started: how
// many levels there are, and whether that one is a test (it carries its graph).
const lineageSQL = `
	WITH RECURSIVE up AS (
	  SELECT id, parent_run_id, graph IS NOT NULL AS has_graph, 0 AS depth FROM ext_flow_run WHERE id = $1
	  UNION ALL
	  SELECT p.id, p.parent_run_id, p.graph IS NOT NULL, up.depth + 1 FROM ext_flow_run p JOIN up ON p.id = up.parent_run_id
	  WHERE up.depth < 20)
	SELECT depth, has_graph FROM up ORDER BY depth DESC LIMIT 1`

// treeSizeSQL counts every run created below the one that started it all.
const treeSizeSQL = `
	WITH RECURSIVE up AS (
	  SELECT id, parent_run_id FROM ext_flow_run WHERE id = $1
	  UNION ALL
	  SELECT p.id, p.parent_run_id FROM ext_flow_run p JOIN up ON p.id = up.parent_run_id),
	down AS (
	  SELECT id FROM up WHERE parent_run_id IS NULL
	  UNION ALL
	  SELECT c.id FROM ext_flow_run c JOIN down ON c.parent_run_id = down.id)
	SELECT count(*) - 1 FROM down`

// roomForChildren reports why a run cannot create more child runs, or "".
func roomForChildren(ctx context.Context, tx pgx.Tx, run flowRun, more int) (string, error) {
	if run.depth >= maxRunDepth {
		return fmt.Sprintf("são no máximo %d níveis de fluxos dentro de fluxos: um fluxo pode estar chamando a si mesmo", maxRunDepth), nil
	}
	var size int
	if err := tx.QueryRow(ctx, treeSizeSQL, run.id).Scan(&size); err != nil {
		return "", fmt.Errorf("count runs: %w", err)
	}
	if size+more > maxRunTree {
		return fmt.Sprintf("a execução passou do limite de %d itens e subfluxos", maxRunTree), nil
	}
	return "", nil
}

func checkSubflowConfig(n FlowNode) error {
	if !connectionIDPattern.MatchString(n.Field) {
		return fmt.Errorf("escolha o fluxo que o nó %q vai chamar", n.ID)
	}
	if n.Prompt != "" {
		return checkSetConfig(n)
	}
	return nil
}

// runSubflow creates the child run the first time and then waits for it.
func (e *FlowEngine) runSubflow(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode, step stepRecord, scope flowScope) (stepResult, error) {
	var status, message string
	var output []byte
	err := tx.QueryRow(ctx, `SELECT status, error, output FROM ext_flow_run WHERE parent_step_id = $1`, step.ID).Scan(&status, &message, &output)
	switch {
	case err == nil:
		switch status {
		case "completed":
			var out any
			if len(output) > 0 {
				if err := json.Unmarshal(output, &out); err != nil {
					return stepResult{}, fmt.Errorf("decode subflow output: %w", err)
				}
			}
			return finished(out), nil
		case "failed":
			return failed("o fluxo chamado falhou: " + message), nil
		case "cancelled":
			return failed("o fluxo chamado foi cancelado"), nil
		}
		return stepResult{}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return stepResult{}, fmt.Errorf("load subflow: %w", err)
	}

	input := scope["entrada"]
	if node.Prompt != "" {
		if input, err = scope.renderJSON(node.Prompt); err != nil {
			return failed(err.Error()), nil
		}
	}
	failure, err := roomForChildren(ctx, tx, run, 1)
	if err != nil || failure != "" {
		return stepResult{failure: failure}, err
	}
	flowID, err := util.ParseUUID(node.Field)
	if err != nil {
		return failed("fluxo inválido"), nil
	}
	var version pgtype.UUID
	var graphRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT v.id, v.graph FROM ext_service s JOIN ext_flow_version v ON v.id = s.version_id
		WHERE s.flow_id = $1 AND s.workspace_id = $2`, flowID, run.ws).Scan(&version, &graphRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return failed("o fluxo chamado não existe ou nunca foi publicado"), nil
	}
	if err != nil {
		return stepResult{}, fmt.Errorf("load called flow: %w", err)
	}
	var graph FlowGraph
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return stepResult{}, fmt.Errorf("decode called flow: %w", err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return stepResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1`, step.ID, map[string]any{"entrada": input}); err != nil {
		return stepResult{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ext_flow_run (workspace_id, flow_id, version_id, status, trigger, current_node, input, created_by, parent_run_id, parent_step_id, loop_index)
		SELECT workspace_id, $2, $3, 'running', $4, $5, $6, created_by, id, $7, 1 FROM ext_flow_run WHERE id = $1`,
		run.id, flowID, version, triggerSubflow, graph.trigger(), raw, step.ID); err != nil {
		return stepResult{}, fmt.Errorf("start called flow: %w", err)
	}
	return stepResult{}, nil
}
