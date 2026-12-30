// Flow executor (RF-28, RF-31). Every step is persisted before the ones after
// it start, so a server restart resumes a run from its completed nodes. Agent nodes
// are ordinary Multica issues assigned to the agent; the executor only creates
// them and watches the resulting task.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/util"
)

// AgentIssue is what the executor asks the host application to create.
type AgentIssue struct {
	WorkspaceID pgtype.UUID
	AgentID     pgtype.UUID
	CreatorID   pgtype.UUID
	Title       string
	Description string
}

// IssueComment is a comment the executor asks the host application to post
// on an issue and to wake the mentioned agent with.
type IssueComment struct {
	WorkspaceID pgtype.UUID
	IssueID     pgtype.UUID
	AgentID     pgtype.UUID
	AuthorID    pgtype.UUID
	// Content already carries the mention link and the idempotency Marker.
	Content string
	// Marker identifies this comment: the host must not post a second comment
	// containing it on the same issue, nor wake the agent twice for it.
	Marker string
}

// TaskOutcome is the state of the latest task an agent has on an issue.
type TaskOutcome struct {
	Status string
	Output string
	Error  string
}

// FlowEngine advances flow runs.
type FlowEngine struct {
	// RequireClientApproval makes publish_social queue each post only after the
	// client approved it.
	RequireClientApproval bool
	Pool                  *pgxpool.Pool
	// Hermes delivers the links of send_approval; nil when sending is off.
	Hermes *Hermes
	// Art refreshes posts from Figma before send_approval; nil without storage.
	Art *ArtSync
	// SendToReview moves a post to the external review status. Injected by the
	// router, so it behaves like a change made by a person.
	SendToReview func(ctx context.Context, workspace, issue pgtype.UUID) error
	// CreateIssue creates an issue assigned to the agent, which enqueues its
	// task. Injected by the router: this package cannot import the service layer.
	CreateIssue func(ctx context.Context, in AgentIssue) (pgtype.UUID, error)
	// TaskOutcome reads the agent's latest task on the issue. Defaults to the database.
	TaskOutcome func(ctx context.Context, issueID, agentID pgtype.UUID) (TaskOutcome, error)
	// CommentOnIssue posts the comment and enqueues the mentioned agent. It must
	// be idempotent per (issue, Marker). Injected by the router.
	CommentOnIssue func(ctx context.Context, in IssueComment) error
	// NextRun computes the next fire time of a cron expression.
	NextRun func(cron, timezone string) (time.Time, error)
	// CancelTask stops one agent task, including a run in progress on a daemon.
	// Injected by the router, like CreateIssue.
	CancelTask func(ctx context.Context, taskID pgtype.UUID) error
	// Now returns the current time; tests replace it. Defaults to time.Now.
	Now func() time.Time
	// Go runs the sending of HTTP requests apart from the tick; without it they
	// are sent inline.
	Go func(func())
	// HTTPClient replaces the guarded client of the HTTP node in tests.
	HTTPClient *http.Client
}

// Run ticks the executor until ctx is cancelled.
func (e *FlowEngine) Run(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if err := e.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("flows: tick failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick fires due scheduled services and advances every running run one step.
func (e *FlowEngine) Tick(ctx context.Context) error {
	if err := e.fireSchedules(ctx); err != nil {
		return err
	}
	rows, err := e.Pool.Query(ctx, `SELECT id FROM ext_flow_run WHERE status IN ('running', 'waiting_approval') ORDER BY created_at LIMIT 1000`)
	if err != nil {
		return fmt.Errorf("list running runs: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		return fmt.Errorf("read running runs: %w", err)
	}
	for _, id := range ids {
		if err := e.Advance(ctx, id); err != nil {
			slog.Error("flows: advance failed", "run_id", util.UUIDToString(id), "error", err)
		}
	}
	if err := e.stopChildRuns(ctx); err != nil {
		return err
	}
	rows, err = e.Pool.Query(ctx, `
		SELECT DISTINCT r.id FROM ext_flow_run r
		JOIN ext_flow_node_run n ON n.run_id = r.id
		WHERE r.status IN ('cancelled', 'failed') AND n.status IN ('running', 'waiting_approval')
		LIMIT 100`)
	if err != nil {
		return fmt.Errorf("list cancelled runs: %w", err)
	}
	ids, err = pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		return fmt.Errorf("read cancelled runs: %w", err)
	}
	for _, id := range ids {
		if err := e.stopCancelledRun(ctx, id); err != nil {
			slog.Error("flows: stopping cancelled run failed", "run_id", util.UUIDToString(id), "error", err)
		}
	}
	return nil
}

// stopCancelledRun stops the open steps of a run that was cancelled, or that
// failed while other branches were still going: it cancels their agent tasks
// and then settles them. It runs from the tick rather than from the HTTP handler
// so that a failed attempt, a restart, or an issue that was still being created
// when the run stopped are all picked up again.
func (e *FlowEngine) stopCancelledRun(ctx context.Context, runID pgtype.UUID) error {
	// An agent step records its input before its issue is created, so only a
	// running step with an input can still be getting one.
	rows, err := e.Pool.Query(ctx, `
		SELECT n.id, n.issue_id, n.status = 'running' AND COALESCE(jsonb_typeof(n.input), '') = 'string',
		  n.started_at < now() - interval '1 minute',
		  CASE WHEN n.error = $2 THEN n.error WHEN r.status = 'failed' THEN 'interrompido porque outro ramo falhou' ELSE 'execução cancelada' END
		FROM ext_flow_node_run n JOIN ext_flow_run r ON r.id = n.run_id
		WHERE r.id = $1 AND r.status IN ('cancelled', 'failed') AND n.status IN ('running', 'waiting_approval')`, runID, stoppedByUser)
	if err != nil {
		return fmt.Errorf("list open steps: %w", err)
	}
	type step struct {
		ID, IssueID pgtype.UUID
		MayGetIssue bool
		Stale       bool
		Reason      string
	}
	steps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[step])
	if err != nil {
		return fmt.Errorf("read open steps: %w", err)
	}
	for _, s := range steps {
		issueID := s.IssueID
		if !issueID.Valid && s.MayGetIssue {
			// The issue may still be on its way; give startAgent time to link it.
			if !s.Stale {
				continue
			}
			// Past that, the server may have died between creating and linking.
			err := e.Pool.QueryRow(ctx, `
				SELECT i.id FROM issue i JOIN ext_flow_node_run n ON n.workspace_id = i.workspace_id
				WHERE n.id = $1 AND i.description LIKE '%flow-step:' || n.id::text || '%' LIMIT 1`, s.ID).Scan(&issueID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("find step issue: %w", err)
			}
		}
		if issueID.Valid {
			if err := e.cancelIssueTasks(ctx, issueID); err != nil {
				return err
			}
		}
		if _, err := e.Pool.Exec(ctx, `
			UPDATE ext_flow_node_run SET status = 'cancelled', error = $2, completed_at = now()
			WHERE id = $1 AND status IN ('running', 'waiting_approval')`, s.ID, s.Reason); err != nil {
			return fmt.Errorf("settle step: %w", err)
		}
	}
	return nil
}

func (e *FlowEngine) cancelIssueTasks(ctx context.Context, issueID pgtype.UUID) error {
	rows, err := e.Pool.Query(ctx, `
		SELECT id FROM agent_task_queue
		WHERE issue_id = $1 AND status NOT IN ('completed', 'failed', 'cancelled')`, issueID)
	if err != nil {
		return fmt.Errorf("list step tasks: %w", err)
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		return fmt.Errorf("read step tasks: %w", err)
	}
	if len(tasks) > 0 && e.CancelTask == nil {
		return errors.New("no task canceller configured")
	}
	for _, id := range tasks {
		if err := e.CancelTask(ctx, id); err != nil {
			return fmt.Errorf("cancel task %s: %w", util.UUIDToString(id), err)
		}
	}
	return nil
}

// flowRun is one locked run while the executor moves it forward.
type flowRun struct {
	id, ws, createdBy pgtype.UUID
	name              string
	// graph is what this run executes; full also holds the loop bodies.
	graph, full    FlowGraph
	stepMode, test bool
	item           int // 1-based position in a loop; 0 otherwise
	depth          int // runs above this one
	input          []byte
}

// stepRecord is the persisted state of one node of a run.
type stepRecord struct {
	ID      pgtype.UUID
	NodeID  string
	Status  string
	IssueID pgtype.UUID
	Output  []byte
	Input   []byte
	Error   string
	Attempt int
}

// stepResult is what one look at a running step found. The zero value means it
// is still going.
type stepResult struct {
	done    bool
	output  any
	failure string // pt-BR, shown to the user
	final   bool   // the failure must not be retried on its own
	start   string // prompt of an agent step whose issue has to be created
	send    *httpCall
}

func failed(msg string) stepResult   { return stepResult{failure: msg} }
func finished(output any) stepResult { return stepResult{done: true, output: output} }

// agentStart is an issue to create once the run's transaction is committed.
type agentStart struct {
	nodeRunID, agentID pgtype.UUID
	nodeID, prompt     string
}

// Advance moves a run one hop: every step that can progress or start does so
// once. The row lock makes it safe to call from several server replicas at once.
func (e *FlowEngine) Advance(ctx context.Context, runID pgtype.UUID) error {
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	run := flowRun{id: runID}
	var graphRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT r.workspace_id, r.created_by, r.input, COALESCE(r.graph, v.graph), f.name, r.step_mode,
		  CASE WHEN r.trigger = 'loop' THEN r.loop_index ELSE 0 END
		FROM ext_flow_run r
		LEFT JOIN ext_flow_version v ON v.id = r.version_id
		JOIN ext_flow f ON f.id = r.flow_id
		WHERE r.id = $1 AND r.status IN ('running', 'waiting_approval')
		  AND NOT EXISTS (SELECT 1 FROM ext_flow_run p WHERE p.id = r.parent_run_id AND p.status IN ('failed', 'cancelled'))
		FOR UPDATE OF r SKIP LOCKED`, runID).Scan(&run.ws, &run.createdBy, &run.input, &graphRaw, &run.name, &run.stepMode, &run.item)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // finished, paused, or being advanced elsewhere
	}
	if err != nil {
		return fmt.Errorf("lock run: %w", err)
	}
	if err := tx.QueryRow(ctx, lineageSQL, runID).Scan(&run.depth, &run.test); err != nil {
		return fmt.Errorf("read lineage: %w", err)
	}
	if err := json.Unmarshal(graphRaw, &run.full); err != nil {
		return fmt.Errorf("decode graph: %w", err)
	}
	run.graph = run.full.outer()

	steps, err := loadSteps(ctx, tx, runID)
	if err != nil {
		return err
	}
	scope, err := run.scope(steps)
	if err != nil {
		return err
	}
	// What can start is decided before anything moves, so a run advances one
	// hop per tick. In step mode new nodes wait for the open ones to finish.
	status, branch := run.graph.progress(steps)
	ready, skipped := run.graph.frontier(status, branch)
	if run.stepMode && openSteps(steps) > 0 {
		ready = nil
	}

	var failedNode, failure string
	var starts []agentStart
	type outgoing struct {
		nodeRunID pgtype.UUID
		call      httpCall
	}
	var sends []outgoing
	apply := func(node FlowNode, step stepRecord, res stepResult) error {
		switch {
		case res.failure != "":
			if retries, _ := retryLimit(node); !res.final && step.Attempt < retries {
				// A new id, so the next attempt creates its own issue and
				// child run and a late answer of this one is ignored.
				_, err := tx.Exec(ctx, `
					UPDATE ext_flow_node_run SET id = gen_random_uuid(), attempt = attempt + 1, error = $2,
					  issue_id = NULL, input = NULL, output = NULL, started_at = clock_timestamp()
					WHERE id = $1`, step.ID, res.failure)
				return err
			}
			if run.graph.catches(node.ID) {
				raw, err := json.Marshal(map[string]any{"erro": res.failure})
				if err != nil {
					return err
				}
				caught := withStatus(step, stepCompleted)
				caught.Output, caught.Error = raw, res.failure
				steps[node.ID] = caught
				_, err = tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'completed', output = $2, error = $3, completed_at = now() WHERE id = $1`, step.ID, raw, res.failure)
				return err
			}
			steps[node.ID] = withStatus(step, stepFailed)
			if failure == "" {
				failedNode, failure = node.ID, res.failure
			}
			_, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'failed', error = $2, completed_at = now() WHERE id = $1`, step.ID, res.failure)
			return err
		case res.done:
			raw, err := json.Marshal(res.output)
			if err != nil {
				return err
			}
			done := withStatus(step, stepCompleted)
			done.Output = raw
			steps[node.ID] = done
			done.Error = ""
			_, err = tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'completed', output = $2, error = '', completed_at = now() WHERE id = $1`, step.ID, raw)
			return err
		case res.start != "":
			agentID, err := util.ParseUUID(node.AgentID)
			if err != nil {
				return err
			}
			starts = append(starts, agentStart{nodeRunID: step.ID, agentID: agentID, nodeID: node.ID, prompt: res.start})
			// The input has to be durable before the issue exists.
			_, err = tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = to_jsonb($2::text) WHERE id = $1`, step.ID, res.start)
			return err
		case res.send != nil:
			sends = append(sends, outgoing{nodeRunID: step.ID, call: *res.send})
		}
		return nil
	}

	// Steps that were already open go first, so their results are recorded even
	// when another branch fails in this same pass.
	for _, node := range run.graph.Nodes {
		step, ok := steps[node.ID]
		if !ok || step.Status != stepRunning {
			continue
		}
		res, err := e.runNode(ctx, tx, run, node, step, scope, status, branch)
		if err != nil {
			return err
		}
		if err := apply(node, step, res); err != nil {
			return err
		}
	}
	if err := insertSkipped(ctx, tx, run, steps, skipped); err != nil {
		return err
	}
	for _, id := range ready {
		if failure != "" {
			break
		}
		node, ok := run.graph.node(id)
		if !ok {
			continue
		}
		step := stepRecord{NodeID: id, Status: stepRunning}
		if node.Type == NodeApproval {
			step.Status = stepWaiting
		}
		if err := tx.QueryRow(ctx, `INSERT INTO ext_flow_node_run (workspace_id, run_id, node_id, status, started_at) VALUES ($1, $2, $3, $4, clock_timestamp()) RETURNING id`, run.ws, run.id, id, step.Status).Scan(&step.ID); err != nil {
			return fmt.Errorf("start node: %w", err)
		}
		steps[id] = step
		res, err := e.runNode(ctx, tx, run, node, step, scope, status, branch)
		if err != nil {
			return err
		}
		if err := apply(node, step, res); err != nil {
			return err
		}
	}

	if failure != "" {
		// Steps of this pass have no issue yet and never will, and their
		// requests are not sent.
		for _, s := range sends {
			starts = append(starts, agentStart{nodeRunID: s.nodeRunID})
		}
		for _, s := range starts {
			if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'cancelled', error = 'interrompido porque outro ramo falhou', completed_at = now() WHERE id = $1`, s.nodeRunID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'failed', error = $2, current_node = $3, active_nodes = '{}', completed_at = now() WHERE id = $1`, run.id, failure, failedNode); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := e.settleRun(ctx, tx, run, steps); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, s := range sends {
		e.send(ctx, s.nodeRunID, s.call)
	}
	for i, s := range starts {
		if err := e.startAgent(ctx, run, s); err != nil {
			ids := make([]pgtype.UUID, 0, len(starts)-i-1)
			for _, rest := range starts[i+1:] {
				ids = append(ids, rest.nodeRunID)
			}
			_, uerr := e.Pool.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'cancelled', error = 'interrompido porque outro ramo falhou', completed_at = now() WHERE id = ANY($1)`, ids)
			return errors.Join(err, uerr)
		}
	}
	return nil
}

func loadSteps(ctx context.Context, tx pgx.Tx, runID pgtype.UUID) (map[string]stepRecord, error) {
	rows, err := tx.Query(ctx, `SELECT id, node_id, status, issue_id, output, input, error, attempt FROM ext_flow_node_run WHERE run_id = $1`, runID)
	if err != nil {
		return nil, fmt.Errorf("load steps: %w", err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stepRecord])
	if err != nil {
		return nil, fmt.Errorf("read steps: %w", err)
	}
	steps := make(map[string]stepRecord, len(list))
	for _, s := range list {
		steps[s.NodeID] = s
	}
	return steps, nil
}

func withStatus(s stepRecord, status string) stepRecord {
	s.Status = status
	return s
}

func openSteps(steps map[string]stepRecord) int {
	n := 0
	for _, s := range steps {
		if s.Status == stepRunning || s.Status == stepWaiting {
			n++
		}
	}
	return n
}

// progress summarizes the steps for frontier: each node's status and the handle
// every completed condition took.
func (g FlowGraph) progress(steps map[string]stepRecord) (status, branch map[string]string) {
	status, branch = map[string]string{}, map[string]string{}
	for id, s := range steps {
		status[id] = s.Status
		n, ok := g.node(id)
		if ok && s.Status == stepCompleted && s.Error != "" {
			branch[id] = handleError
			continue
		}
		if !ok || s.Status != stepCompleted || branchHandles(n) == nil {
			continue
		}
		var out struct {
			Resultado bool   `json:"resultado"`
			Caso      string `json:"caso"`
		}
		if json.Unmarshal(s.Output, &out) != nil {
			continue
		}
		if n.Type == NodeSwitch {
			branch[id] = out.Caso
		} else {
			branch[id] = strconv.FormatBool(out.Resultado)
		}
	}
	return status, branch
}

func insertSkipped(ctx context.Context, tx pgx.Tx, run flowRun, steps map[string]stepRecord, ids []string) error {
	for _, id := range ids {
		if _, ok := steps[id]; ok {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ext_flow_node_run (workspace_id, run_id, node_id, status, started_at, completed_at) VALUES ($1, $2, $3, 'skipped', clock_timestamp(), clock_timestamp())`, run.ws, run.id, id); err != nil {
			return fmt.Errorf("skip node: %w", err)
		}
		steps[id] = stepRecord{NodeID: id, Status: stepSkipped}
	}
	return nil
}

// settleRun records where the run stands after a pass: finished, paused between
// steps of a test, waiting only for people, or still going.
func (e *FlowEngine) settleRun(ctx context.Context, tx pgx.Tx, run flowRun, steps map[string]stepRecord) error {
	status, branch := run.graph.progress(steps)
	next, skipped := run.graph.frontier(status, branch)
	if err := insertSkipped(ctx, tx, run, steps, skipped); err != nil {
		return err
	}
	active := []string{}
	running, waiting := 0, 0
	for _, n := range run.graph.Nodes {
		switch steps[n.ID].Status {
		case stepRunning:
			running++
			active = append(active, n.ID)
		case stepWaiting:
			waiting++
			active = append(active, n.ID)
		}
	}
	active = append(active, next...)

	if len(active) == 0 {
		// One reached output is the result itself; several are keyed by node.
		outputs := map[string]json.RawMessage{}
		var only json.RawMessage
		for _, n := range run.graph.Nodes {
			if s := steps[n.ID]; n.Type == NodeOutput && s.Status == stepCompleted {
				outputs[n.ID], only = s.Output, s.Output
			}
		}
		var raw []byte
		switch {
		case len(outputs) == 1:
			raw = only
		case len(outputs) > 1:
			var err error
			if raw, err = json.Marshal(outputs); err != nil {
				return err
			}
		}
		if run.item > 0 {
			var err error
			if raw, err = run.itemOutput(steps); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'completed', output = $2, active_nodes = '{}', completed_at = now() WHERE id = $1`, run.id, raw)
		return err
	}

	state := "running"
	switch {
	case run.stepMode && running == 0 && waiting == 0:
		state = "paused"
	case running == 0 && waiting > 0 && len(next) == 0:
		state = "waiting_approval"
	}
	_, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = $2, current_node = $3, active_nodes = $4 WHERE id = $1`, run.id, state, active[0], active)
	return err
}

// itemOutput is the result of one loop iteration: what the nodes that end the
// body answered. One is the result itself; several are keyed by node.
func (r flowRun) itemOutput(steps map[string]stepRecord) ([]byte, error) {
	// A node ends the item when the way it went has nothing after it.
	continues := map[string]bool{}
	for _, e := range r.graph.Edges {
		if (e.Handle == handleError) == (steps[e.Source].Error != "") {
			continues[e.Source] = true
		}
	}
	outputs := map[string]json.RawMessage{}
	var only json.RawMessage
	for _, n := range r.graph.Nodes {
		if s := steps[n.ID]; !continues[n.ID] && n.Type != NodeTrigger && s.Status == stepCompleted {
			outputs[n.ID], only = s.Output, s.Output
		}
	}
	if len(outputs) > 1 {
		return json.Marshal(outputs)
	}
	return only, nil
}

// runNode starts or checks one running step. It only returns an error for
// infrastructure problems; a node that cannot work returns a failure.
func (e *FlowEngine) runNode(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode, step stepRecord, scope flowScope, status, branch map[string]string) (stepResult, error) {
	switch node.Type {
	case NodeTrigger:
		return finished(scope["entrada"]), nil

	case NodeCondition:
		result, err := scope.evaluate(node)
		if err != nil {
			return failed(err.Error()), nil
		}
		return finished(map[string]any{"resultado": result}), nil

	case NodeJoin:
		out := map[string]any{}
		for _, edge := range run.graph.Edges {
			if edge.Target != node.ID || status[edge.Source] != stepCompleted || !run.graph.takes(edge, branch) {
				continue
			}
			if v, ok := scope.lookup("nos." + edge.Source + ".saida"); ok {
				out[edge.Source] = v
			}
		}
		return finished(out), nil

	case NodeSwitch:
		out, err := scope.switchCase(node)
		if err != nil {
			return failed(err.Error()), nil
		}
		return finished(out), nil

	case NodeSet:
		out, err := scope.renderJSON(node.Prompt)
		if err != nil {
			return failed(err.Error()), nil
		}
		return finished(out), nil

	case NodeSubflow:
		return e.runSubflow(ctx, tx, run, node, step, scope)

	case NodeHTTP:
		return e.runHTTP(ctx, tx, run, node, step, scope)

	case NodeWait:
		return e.runWait(ctx, tx, node, step)

	case NodeCode:
		out, err := runJavaScript(ctx, node.Prompt, scope)
		if err != nil {
			return failed(err.Error()), nil
		}
		return finished(out), nil

	case NodeLoop:
		return e.runLoop(ctx, tx, run, node, step, scope)

	case NodeApproval:
		message, err := scope.render(node.Prompt)
		if err != nil {
			return failed(err.Error()), nil
		}
		_, err = tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = to_jsonb($2::text) WHERE id = $1`, step.ID, message)
		return stepResult{}, err

	case NodeOutput:
		if node.Prompt == "" {
			return finished(scope["entrada"]), nil
		}
		text, err := scope.render(node.Prompt)
		if err != nil {
			return failed(err.Error()), nil
		}
		return finished(parseAgentOutput(text)), nil

	case NodeCommentChildren:
		return e.commentChildren(ctx, tx, run, step.ID, node, scope)

	case NodePublishSocial:
		return e.publishSocial(ctx, tx, run, node)

	case NodeSendApproval:
		return e.sendApproval(ctx, tx, run, node, step)

	case NodeAgent:
		agentID, err := util.ParseUUID(node.AgentID)
		if err != nil {
			return failed("agente inválido"), nil
		}
		if !step.IssueID.Valid {
			prompt, err := scope.render(node.Prompt)
			if err != nil {
				return failed(err.Error()), nil
			}
			if run.graph.needsSubIssues(node.ID) {
				prompt += subIssueInstruction
			}
			return stepResult{start: prompt}, nil
		}
		outcome, err := e.taskOutcome(ctx, step.IssueID, agentID)
		if err != nil {
			return stepResult{}, err
		}
		switch outcome.Status {
		case "completed":
			return finished(parseAgentOutput(outcome.Output)), nil
		case "failed", "cancelled", "missing":
			msg := outcome.Error
			if msg == "" {
				msg = "a tarefa do agente terminou com status " + outcome.Status
			}
			return failed(msg), nil
		}
		return stepResult{}, nil // still queued or running
	}
	return failed("tipo de nó desconhecido"), nil
}

// subIssueInstruction is added to the prompt of an agent step whose sub-issues a
// later node reads, so a flow does not depend on its author remembering to ask.
const subIssueInstruction = "\n\n---\nObrigatório: um próximo passo deste fluxo lê os itens das sub-issues. " +
	"Crie cada item como uma sub-issue da própria issue desta tarefa (multica issue create --parent <id desta issue>); " +
	"itens escritos só na resposta se perdem. Item já pronto para revisão deve ficar com status in_review."

// needsSubIssues reports whether a node reads the sub-issues of the agent step id.
func (g FlowGraph) needsSubIssues(id string) bool {
	for _, n := range g.Nodes {
		switch n.Type {
		case NodeCommentChildren, NodePublishSocial, NodeSendApproval:
			if strings.TrimSpace(n.Field) == id {
				return true
			}
		}
	}
	return false
}

// subIssueFinished reports whether the agent is done with a sub-issue. Agents
// here hand their work over in review (in_review_internal, or in_review once a
// person looks at it) instead of closing the issue, so review counts as finished
// together with done and cancelled. Only backlog, todo, in_progress and blocked
// keep the node waiting.
func subIssueFinished(status string) bool {
	switch status {
	case "done", "published", "cancelled", "in_review_internal", "in_review":
		return true
	}
	return false
}

// commentChildren runs a comment_children node. It waits (returning the zero
// result, so the next tick looks again) until every sub-issue of the source step is finished
// (see subIssueFinished), then comments on each one that was not cancelled, mentioning the node's agent.
//
// The run row stays locked for the whole call, so two server replicas cannot
// comment twice; CommentOnIssue is idempotent for the case where a crash
// happens between the comments and the commit.
func (e *FlowEngine) commentChildren(ctx context.Context, tx pgx.Tx, run flowRun, nodeRunID pgtype.UUID, node FlowNode, scope flowScope) (stepResult, error) {
	if e.CommentOnIssue == nil {
		return failed("o servidor não está configurado para comentar em issues"), nil
	}
	children, failure, err := sourceChildren(ctx, tx, run.id, run.ws, node.Field)
	if err != nil {
		return stepResult{}, err
	}
	if failure != "" {
		return failed(failure), nil
	}
	if !childrenFinished(children) {
		return stepResult{}, nil // still being worked on
	}
	agentID, err := util.ParseUUID(node.AgentID)
	if err != nil {
		return failed("agente inválido"), nil
	}
	text, err := scope.render(node.Prompt)
	if err != nil {
		return failed(err.Error()), nil
	}
	var agentName string
	if err := tx.QueryRow(ctx, `SELECT name FROM agent WHERE id = $1 AND workspace_id = $2`, agentID, run.ws).Scan(&agentName); err != nil {
		return failed("o agente a mencionar não existe neste workspace"), nil
	}
	marker := "flow-step:" + util.UUIDToString(nodeRunID)
	content := fmt.Sprintf("[@%s](mention://agent/%s) %s\n\n<!-- %s -->", agentName, util.UUIDToString(agentID), text, marker)
	commented := []string{}
	for _, c := range children {
		if c.Status == "cancelled" {
			continue // nothing to schedule
		}
		if err := e.CommentOnIssue(ctx, IssueComment{WorkspaceID: run.ws, IssueID: c.ID, AgentID: agentID, AuthorID: run.createdBy, Content: content, Marker: marker}); err != nil {
			return stepResult{}, fmt.Errorf("comment on %s: %w", util.UUIDToString(c.ID), err)
		}
		commented = append(commented, util.UUIDToString(c.ID))
	}
	return finished(map[string]any{"comentadas": len(commented), "issues": commented}), nil
}

// startAgent creates the issue of an agent step, outside the run's transaction:
// the step row, already committed, gives the marker that prevents a second
// issue after a crash. A failure to create it fails the step and the run.
func (e *FlowEngine) startAgent(ctx context.Context, run flowRun, in agentStart) error {
	marker := "flow-step:" + util.UUIDToString(in.nodeRunID)
	var issueID pgtype.UUID
	err := e.Pool.QueryRow(ctx, `SELECT id FROM issue WHERE workspace_id = $1 AND description LIKE '%' || $2 || '%' LIMIT 1`, run.ws, marker).Scan(&issueID)
	if errors.Is(err, pgx.ErrNoRows) {
		issueID, err = e.CreateIssue(ctx, AgentIssue{
			WorkspaceID: run.ws, AgentID: in.agentID, CreatorID: run.createdBy,
			Title:       run.issueTitle(in.nodeID),
			Description: in.prompt + "\n\n---\nEtapa de um fluxo automatizado. O texto final da sua resposta é a saída desta etapa; se ela tiver campos, responda só com um objeto JSON.\n" + marker,
		})
	}
	if err != nil {
		_, uerr := e.Pool.Exec(ctx, `
			WITH n AS (UPDATE ext_flow_node_run SET status = 'failed', error = $3, completed_at = now() WHERE id = $2)
			UPDATE ext_flow_run SET status = 'failed', error = $3, current_node = $4, active_nodes = '{}', completed_at = now()
			WHERE id = $1 AND status IN ('running', 'waiting_approval')`,
			run.id, in.nodeRunID, "não foi possível criar a tarefa: "+err.Error(), in.nodeID)
		return errors.Join(err, uerr)
	}
	_, err = e.Pool.Exec(ctx, `UPDATE ext_flow_node_run SET issue_id = $2 WHERE id = $1 AND issue_id IS NULL`, in.nodeRunID, issueID)
	return err
}

func (r flowRun) issueTitle(nodeID string) string {
	if r.item > 0 {
		return fmt.Sprintf("[%s] %s (item %d)", r.name, nodeID, r.item)
	}
	return fmt.Sprintf("[%s] %s", r.name, nodeID)
}

func (e *FlowEngine) taskOutcome(ctx context.Context, issueID, agentID pgtype.UUID) (TaskOutcome, error) {
	if e.TaskOutcome != nil {
		return e.TaskOutcome(ctx, issueID, agentID)
	}
	var out TaskOutcome
	err := e.Pool.QueryRow(ctx, `
		SELECT status, COALESCE(result->>'output', ''), COALESCE(error, '')
		FROM agent_task_queue WHERE issue_id = $1 AND agent_id = $2
		ORDER BY created_at DESC, attempt DESC LIMIT 1`, issueID, agentID).Scan(&out.Status, &out.Output, &out.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskOutcome{Status: "missing", Error: "o agente não recebeu a tarefa: confira se ele tem um runtime ativo"}, nil
	}
	return out, err
}

func logFlowError(message string, err error) { slog.Error(message, "error", err) }

// scope is the data nodes can reference: the run input and the outputs of the
// completed steps.
func (r flowRun) scope(steps map[string]stepRecord) (flowScope, error) {
	var input any
	if err := json.Unmarshal(r.input, &input); err != nil {
		return nil, fmt.Errorf("decode run input: %w", err)
	}
	out := flowScope{"entrada": input}
	nodes := map[string]any{}
	// The input of a loop item is already a scope: the parent's data plus the
	// item.
	if item, ok := input.(map[string]any); ok && r.item > 0 {
		out = flowScope(item)
		if before, ok := item["nos"].(map[string]any); ok {
			nodes = before
		}
	}
	for id, s := range steps {
		if s.Status != stepCompleted {
			continue
		}
		var output any
		if len(s.Output) > 0 {
			if err := json.Unmarshal(s.Output, &output); err != nil {
				return nil, fmt.Errorf("decode node output: %w", err)
			}
		}
		nodes[id] = map[string]any{"saida": output}
	}
	out["nos"] = nodes
	return out, nil
}

// fireSchedules starts a run for every active service whose cron is due.
// Claiming the row and moving next_run_at happen in one transaction.
func (e *FlowEngine) fireSchedules(ctx context.Context) error {
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		SELECT flow_id, cron, timezone FROM ext_service
		WHERE active AND cron IS NOT NULL AND next_run_at <= now()
		FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return fmt.Errorf("list due services: %w", err)
	}
	type due struct {
		FlowID         pgtype.UUID
		Cron, Timezone string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil {
		return fmt.Errorf("read due services: %w", err)
	}
	for _, d := range list {
		next, err := e.NextRun(d.Cron, d.Timezone)
		if err != nil {
			if _, err := tx.Exec(ctx, `UPDATE ext_service SET active = FALSE WHERE flow_id = $1`, d.FlowID); err != nil {
				return err
			}
			continue
		}
		if _, err := startServiceRun(ctx, tx, d.FlowID, "schedule", []byte(`{}`)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_service SET next_run_at = $2 WHERE flow_id = $1`, d.FlowID, next); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// startServiceRun creates a run of the published version a service points to.
func startServiceRun(ctx context.Context, q rowQuerier, flowID pgtype.UUID, trigger string, input []byte) (string, error) {
	var graphRaw []byte
	var versionID pgtype.UUID
	err := q.QueryRow(ctx, `
		SELECT v.id, v.graph FROM ext_service s JOIN ext_flow_version v ON v.id = s.version_id
		WHERE s.flow_id = $1 AND s.active`, flowID).Scan(&versionID, &graphRaw)
	if err != nil {
		return "", err
	}
	var graph FlowGraph
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return "", err
	}
	var id string
	err = q.QueryRow(ctx, `
		INSERT INTO ext_flow_run (workspace_id, flow_id, version_id, status, trigger, current_node, input, created_by)
		SELECT workspace_id, flow_id, version_id, 'running', $2, $3, $4, updated_by FROM ext_service WHERE flow_id = $1
		RETURNING id::text`, flowID, trigger, graph.trigger(), input).Scan(&id)
	return id, err
}
