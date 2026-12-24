// The "for each item" loop. The nodes after a loop's "item" handle are its
// body: the executor never runs them in the parent run. It creates one child run
// of the body per item of the list, so parallel branches, conditions, joins and
// approvals work inside a loop exactly as outside it.
package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	handleItem = "item"
	handleDone = "done"

	loopParallel = "parallel"

	// Every item with an agent creates an issue and spends tokens, so a loop
	// is always bounded.
	defaultLoopLimit = 20
	maxLoopLimit     = 100
)

// body is the set of nodes the loop repeats.
func (g FlowGraph) body(loopID string) map[string]bool {
	body := map[string]bool{}
	for _, e := range g.Edges {
		if e.Source == loopID && e.Handle == handleItem {
			for id := range g.descendants(e.Target) {
				body[id] = true
			}
		}
	}
	return body
}

// bodies maps every node inside a loop to that loop.
func (g FlowGraph) bodies() map[string]string {
	in := map[string]string{}
	for _, n := range g.Nodes {
		if n.Type == NodeLoop {
			for id := range g.body(n.ID) {
				in[id] = n.ID
			}
		}
	}
	return in
}

// outer is the graph a run executes itself: without the loop bodies, which
// belong to the child runs.
func (g FlowGraph) outer() FlowGraph {
	in := g.bodies()
	if len(in) == 0 {
		return g
	}
	out := FlowGraph{}
	for _, n := range g.Nodes {
		if in[n.ID] == "" {
			out.Nodes = append(out.Nodes, n)
		}
	}
	for _, e := range g.Edges {
		if in[e.Source] == "" && in[e.Target] == "" {
			out.Edges = append(out.Edges, e)
		}
	}
	return out
}

// inner is the graph of one iteration: the body, started by a trigger that
// takes the loop's place.
func (g FlowGraph) inner(loopID string) FlowGraph {
	body := g.body(loopID)
	out := FlowGraph{Nodes: []FlowNode{{ID: loopID, Type: NodeTrigger}}}
	for _, n := range g.Nodes {
		if body[n.ID] {
			out.Nodes = append(out.Nodes, n)
		}
	}
	for _, e := range g.Edges {
		switch {
		case e.Source == loopID && e.Handle == handleItem:
			out.Edges = append(out.Edges, FlowEdge{Source: loopID, Target: e.Target})
		case body[e.Source] && body[e.Target]:
			out.Edges = append(out.Edges, e)
		}
	}
	return out
}

func loopLimit(n FlowNode) (int, error) {
	value := strings.TrimSpace(n.Value)
	if value == "" {
		return defaultLoopLimit, nil
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > maxLoopLimit {
		return 0, fmt.Errorf("o limite de itens do nó %q precisa ser um número de 1 a %d", n.ID, maxLoopLimit)
	}
	return limit, nil
}

func checkLoopConfig(n FlowNode) error {
	if strings.TrimSpace(n.Field) == "" {
		return fmt.Errorf("escolha a lista que o nó %q vai percorrer", n.ID)
	}
	_, err := loopLimit(n)
	return err
}

// checkLoops requires each loop body to be a closed part of the graph: entered
// only through "item" and never reconnecting with what comes after the loop.
func (g FlowGraph) checkLoops() error {
	for _, loop := range g.Nodes {
		if loop.Type != NodeLoop {
			continue
		}
		body := g.body(loop.ID)
		after := map[string]bool{}
		for _, e := range g.Edges {
			if e.Source == loop.ID && e.Handle == handleDone {
				for id := range g.descendants(e.Target) {
					after[id] = true
				}
			}
		}
		leaks := fmt.Errorf("o trecho repetido do nó %q não pode se ligar ao resto do fluxo: continue pela saída \"depois\"", loop.ID)
		for id := range body {
			if after[id] {
				return leaks
			}
		}
		for _, e := range g.Edges {
			if body[e.Target] && !body[e.Source] && (e.Source != loop.ID || e.Handle != handleItem) {
				return leaks
			}
		}
		for _, n := range g.Nodes {
			if body[n.ID] && (n.Type == NodeLoop || n.Type == NodeOutput) {
				return fmt.Errorf("o nó %q não pode ficar dentro de um loop", n.ID)
			}
		}
	}
	return nil
}

// loopItems reads the list a loop goes through. Agents answer in text, so a
// string holding a JSON array counts as the array.
func (s flowScope) loopItems(n FlowNode) ([]any, error) {
	v, ok := s.lookup(n.Field)
	if !ok {
		return nil, fmt.Errorf("campo não encontrado: %s", n.Field)
	}
	if text, isText := v.(string); isText {
		body := strings.TrimSpace(text)
		if strings.HasPrefix(body, "```") {
			if nl := strings.IndexByte(body, '\n'); nl >= 0 {
				body = strings.TrimSpace(strings.TrimSuffix(body[nl+1:], "```"))
			}
		}
		var list []any
		if json.Unmarshal([]byte(body), &list) == nil {
			v = list
		}
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%q não é uma lista", n.Field)
	}
	return list, nil
}

// runLoop creates the child runs still due and finishes the step once every
// item has completed. The children are rows of the same transaction, so a
// crash cannot create an item twice.
func (e *FlowEngine) runLoop(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode, step stepRecord, scope flowScope) (stepResult, error) {
	items, err := scope.loopItems(node)
	if err != nil {
		return failed(err.Error()), nil
	}
	limit, err := loopLimit(node)
	if err != nil {
		return failed(err.Error()), nil
	}
	if len(items) > limit {
		return failed(fmt.Sprintf("a lista tem %d itens e o limite do nó é %d", len(items), limit)), nil
	}
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1 AND input IS NULL`, step.ID, map[string]any{"itens": items}); err != nil {
		return stepResult{}, fmt.Errorf("record items: %w", err)
	}
	inner := run.full.inner(node.ID)
	if len(items) > 0 && len(inner.Edges) == 0 {
		return failed("conecte a saída \"item\" do nó ao que deve repetir"), nil
	}

	rows, err := tx.Query(ctx, `SELECT status, output, error FROM ext_flow_run WHERE parent_step_id = $1 ORDER BY loop_index`, step.ID)
	if err != nil {
		return stepResult{}, fmt.Errorf("load items: %w", err)
	}
	type child struct {
		Status string
		Output []byte
		Error  string
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return stepResult{}, fmt.Errorf("read items: %w", err)
	}
	open := 0
	results := make([]any, 0, len(children))
	for i, c := range children {
		switch c.Status {
		case "failed":
			return failed(fmt.Sprintf("item %d: %s", i+1, c.Error)), nil
		case "cancelled":
			return failed(fmt.Sprintf("item %d foi cancelado", i+1)), nil
		case "completed":
			var out any
			if len(c.Output) > 0 {
				if err := json.Unmarshal(c.Output, &out); err != nil {
					return stepResult{}, fmt.Errorf("decode item output: %w", err)
				}
			}
			results = append(results, out)
		default:
			open++
		}
	}
	if len(results) == len(items) {
		return finished(map[string]any{"itens": results, "total": len(results)}), nil
	}

	create := len(items) - len(children)
	if node.Operator != loopParallel {
		create = min(create, max(1-open, 0))
	}
	if create == 0 {
		return stepResult{}, nil
	}
	if failure, err := roomForChildren(ctx, tx, run, create); err != nil || failure != "" {
		return stepResult{failure: failure}, err
	}
	graph, err := json.Marshal(inner)
	if err != nil {
		return stepResult{}, err
	}
	for i := len(children); i < len(children)+create; i++ {
		input, err := json.Marshal(map[string]any{
			"entrada": scope["entrada"], "nos": scope["nos"], "item": items[i], "indice": i + 1,
		})
		if err != nil {
			return stepResult{}, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ext_flow_run (workspace_id, flow_id, version_id, graph, status, trigger, current_node, input, created_by, parent_run_id, parent_step_id, loop_index)
			SELECT workspace_id, flow_id, version_id, $2, 'running', 'loop', $3, $4, created_by, id, $5, $6 FROM ext_flow_run WHERE id = $1`,
			run.id, graph, node.ID, input, step.ID, i+1); err != nil {
			return stepResult{}, fmt.Errorf("create item %d: %w", i+1, err)
		}
	}
	return stepResult{}, nil
}

// stopChildRuns cancels the items of runs that were cancelled or failed. Their
// steps and agent tasks are then settled like those of any cancelled run.
func (e *FlowEngine) stopChildRuns(ctx context.Context) error {
	_, err := e.Pool.Exec(ctx, `
		UPDATE ext_flow_run c SET status = 'cancelled', active_nodes = '{}', completed_at = now()
		FROM ext_flow_run p
		WHERE c.parent_run_id = p.id AND c.status IN ('running', 'waiting_approval')
		  AND (p.status IN ('failed', 'cancelled')
		    -- Its step was discarded, by a retry or by deleting the caller.
		    OR NOT EXISTS (SELECT 1 FROM ext_flow_node_run s WHERE s.id = c.parent_step_id))`)
	if err != nil {
		return fmt.Errorf("cancel loop items: %w", err)
	}
	return nil
}

// loopIterations is the SQL that lists the items of a loop step.
const loopIterations = `
	SELECT jsonb_agg(jsonb_build_object('id', c.id, 'index', c.loop_index, 'trigger', c.trigger, 'status', c.status, 'error', c.error,
	  'waiting', COALESCE((SELECT jsonb_agg(w.node_id ORDER BY w.node_id) FROM ext_flow_node_run w
	    WHERE w.run_id = c.id AND w.status = 'waiting_approval'), '[]'),
	  -- Approvals further down, in the runs that this one created.
	  'nested', COALESCE((
	    WITH RECURSIVE d AS (
	      SELECT id FROM ext_flow_run WHERE parent_run_id = c.id
	      UNION ALL
	      SELECT x.id FROM ext_flow_run x JOIN d ON x.parent_run_id = d.id)
	    SELECT jsonb_agg(jsonb_build_object('run_id', w.run_id, 'node_id', w.node_id))
	    FROM ext_flow_node_run w JOIN d ON w.run_id = d.id WHERE w.status = 'waiting_approval'), '[]')) ORDER BY c.loop_index)
	FROM ext_flow_run c WHERE c.parent_step_id = n.id`
