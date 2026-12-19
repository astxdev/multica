// Flow executor (RF-28). Every step is persisted before the next one starts,
// so a server restart resumes a run from its last completed node. Agent nodes
// are ordinary Multica issues assigned to the agent; the executor only creates
// them and watches the resulting task.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	Pool *pgxpool.Pool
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
	rows, err := e.Pool.Query(ctx, `SELECT id FROM ext_flow_run WHERE status = 'running' ORDER BY created_at LIMIT 100`)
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
	rows, err = e.Pool.Query(ctx, `
		SELECT DISTINCT r.id FROM ext_flow_run r
		JOIN ext_flow_node_run n ON n.run_id = r.id
		WHERE r.status = 'cancelled' AND n.status IN ('running', 'waiting_approval')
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

// stopCancelledRun cancels the agent tasks of a cancelled run and then settles
// its open steps. It runs from the tick rather than from the HTTP handler so
// that a failed attempt, a restart, or an issue that was still being created
// when the user clicked cancel are all picked up again.
func (e *FlowEngine) stopCancelledRun(ctx context.Context, runID pgtype.UUID) error {
	rows, err := e.Pool.Query(ctx, `
		SELECT n.id, n.issue_id, n.started_at < now() - interval '1 minute'
		FROM ext_flow_node_run n JOIN ext_flow_run r ON r.id = n.run_id
		WHERE r.id = $1 AND r.status = 'cancelled' AND n.status IN ('running', 'waiting_approval')`, runID)
	if err != nil {
		return fmt.Errorf("list open steps: %w", err)
	}
	type step struct {
		ID, IssueID pgtype.UUID
		Stale       bool
	}
	steps, err := pgx.CollectRows(rows, pgx.RowToStructByPos[step])
	if err != nil {
		return fmt.Errorf("read open steps: %w", err)
	}
	for _, s := range steps {
		issueID := s.IssueID
		if !issueID.Valid {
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
			UPDATE ext_flow_node_run SET status = 'failed', error = 'execução cancelada', completed_at = now()
			WHERE id = $1 AND status IN ('running', 'waiting_approval')`, s.ID); err != nil {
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

// Advance performs at most one state transition of a run. The row lock makes
// it safe to call from several server replicas at once.
func (e *FlowEngine) Advance(ctx context.Context, runID pgtype.UUID) error {
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ws, createdBy pgtype.UUID
	var current, flowName string
	var input, graphRaw []byte
	err = tx.QueryRow(ctx, `
		SELECT r.workspace_id, r.created_by, r.current_node, r.input, COALESCE(r.graph, v.graph), f.name
		FROM ext_flow_run r
		LEFT JOIN ext_flow_version v ON v.id = r.version_id
		JOIN ext_flow f ON f.id = r.flow_id
		WHERE r.id = $1 AND r.status = 'running'
		FOR UPDATE OF r SKIP LOCKED`, runID).Scan(&ws, &createdBy, &current, &input, &graphRaw, &flowName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // finished, paused, or being advanced elsewhere
	}
	if err != nil {
		return fmt.Errorf("lock run: %w", err)
	}
	var graph FlowGraph
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return fmt.Errorf("decode graph: %w", err)
	}
	node, ok := graph.node(current)
	if !ok {
		return e.fail(ctx, tx, runID, current, "nó atual não existe na versão publicada")
	}
	scope, err := e.scope(ctx, tx, runID, input)
	if err != nil {
		return err
	}

	var nodeRunID, issueID pgtype.UUID
	var nodeStatus string
	err = tx.QueryRow(ctx, `SELECT id, status, issue_id FROM ext_flow_node_run WHERE run_id = $1 AND node_id = $2`, runID, current).Scan(&nodeRunID, &nodeStatus, &issueID)
	if errors.Is(err, pgx.ErrNoRows) {
		nodeStatus = "running"
		if node.Type == NodeApproval {
			nodeStatus = "waiting_approval"
		}
		err = tx.QueryRow(ctx, `INSERT INTO ext_flow_node_run (workspace_id, run_id, node_id, status) VALUES ($1, $2, $3, $4) RETURNING id`, ws, runID, current, nodeStatus).Scan(&nodeRunID)
	}
	if err != nil {
		return fmt.Errorf("load node run: %w", err)
	}

	switch node.Type {
	case NodeTrigger:
		return e.complete(ctx, tx, runID, nodeRunID, scope["entrada"], graph.next(current, ""))

	case NodeCondition:
		result, err := scope.evaluate(node)
		if err != nil {
			return e.fail(ctx, tx, runID, current, err.Error())
		}
		handle := "false"
		if result {
			handle = "true"
		}
		return e.complete(ctx, tx, runID, nodeRunID, map[string]any{"resultado": result}, graph.next(current, handle))

	case NodeApproval:
		if nodeStatus == "completed" {
			return e.complete(ctx, tx, runID, nodeRunID, map[string]any{"aprovado": true}, graph.next(current, ""))
		}
		message, err := scope.render(node.Prompt)
		if err != nil {
			return e.fail(ctx, tx, runID, current, err.Error())
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = to_jsonb($2::text) WHERE id = $1`, nodeRunID, message); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'waiting_approval' WHERE id = $1`, runID); err != nil {
			return err
		}
		return tx.Commit(ctx)

	case NodeOutput:
		var output any = scope["entrada"]
		if node.Prompt != "" {
			text, err := scope.render(node.Prompt)
			if err != nil {
				return e.fail(ctx, tx, runID, current, err.Error())
			}
			output = parseAgentOutput(text)
		}
		raw, err := json.Marshal(output)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'completed', output = $2, completed_at = now() WHERE id = $1`, nodeRunID, raw); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'completed', output = $2, completed_at = now() WHERE id = $1`, runID, raw); err != nil {
			return err
		}
		return tx.Commit(ctx)

	case NodeCommentChildren:
		return e.commentChildren(ctx, tx, runID, nodeRunID, ws, createdBy, node, scope, graph.next(current, ""))

	case NodeAgent:
		agentID, err := util.ParseUUID(node.AgentID)
		if err != nil {
			return e.fail(ctx, tx, runID, current, "agente inválido")
		}
		if !issueID.Valid {
			return e.startAgent(ctx, tx, runID, nodeRunID, ws, agentID, createdBy, node, scope, flowName)
		}
		outcome, err := e.taskOutcome(ctx, issueID, agentID)
		if err != nil {
			return err
		}
		switch outcome.Status {
		case "completed":
			return e.complete(ctx, tx, runID, nodeRunID, parseAgentOutput(outcome.Output), graph.next(current, ""))
		case "failed", "cancelled", "missing":
			msg := outcome.Error
			if msg == "" {
				msg = "a tarefa do agente terminou com status " + outcome.Status
			}
			return e.fail(ctx, tx, runID, current, msg)
		}
		return nil // still queued or running
	}
	return e.fail(ctx, tx, runID, current, "tipo de nó desconhecido")
}

// subIssueFinished reports whether the agent is done with a sub-issue. Agents
// here hand their work over in review (in_review_internal, or in_review once a
// person looks at it) instead of closing the issue, so review counts as finished
// together with done and cancelled. Only backlog, todo, in_progress and blocked
// keep the node waiting.
func subIssueFinished(status string) bool {
	switch status {
	case "done", "cancelled", "in_review_internal", "in_review":
		return true
	}
	return false
}

// commentChildren runs a comment_children node. It waits (returning nil, so the
// next tick looks again) until every sub-issue of the source step is finished
// (see subIssueFinished), then comments on each one that was not cancelled, mentioning the node's agent.
//
// The run row stays locked for the whole call, so two server replicas cannot
// comment twice; CommentOnIssue is idempotent for the case where a crash
// happens between the comments and the commit.
func (e *FlowEngine) commentChildren(ctx context.Context, tx pgx.Tx, runID, nodeRunID, ws, createdBy pgtype.UUID, node FlowNode, scope flowScope, next string) error {
	if e.CommentOnIssue == nil {
		return e.fail(ctx, tx, runID, node.ID, "o servidor não está configurado para comentar em issues")
	}
	var sourceIssue pgtype.UUID
	err := tx.QueryRow(ctx, `SELECT issue_id FROM ext_flow_node_run WHERE run_id = $1 AND node_id = $2 AND status = 'completed'`, runID, node.Field).Scan(&sourceIssue)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !sourceIssue.Valid) {
		return e.fail(ctx, tx, runID, node.ID, fmt.Sprintf("o passo %q ainda não rodou ou não tem issue", node.Field))
	}
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, status FROM issue WHERE workspace_id = $1 AND parent_issue_id = $2 ORDER BY created_at, id`, ws, sourceIssue)
	if err != nil {
		return fmt.Errorf("list sub-issues: %w", err)
	}
	type child struct {
		ID     pgtype.UUID
		Status string
	}
	children, err := pgx.CollectRows(rows, pgx.RowToStructByPos[child])
	if err != nil {
		return fmt.Errorf("read sub-issues: %w", err)
	}
	if len(children) == 0 {
		return e.fail(ctx, tx, runID, node.ID, fmt.Sprintf("o passo %q não criou sub-issues: peça no prompt dele para criar cada item como sub-issue da própria issue (multica issue create --parent)", node.Field))
	}
	for _, c := range children {
		if !subIssueFinished(c.Status) {
			return nil // still being worked on
		}
	}
	agentID, err := util.ParseUUID(node.AgentID)
	if err != nil {
		return e.fail(ctx, tx, runID, node.ID, "agente inválido")
	}
	text, err := scope.render(node.Prompt)
	if err != nil {
		return e.fail(ctx, tx, runID, node.ID, err.Error())
	}
	var agentName string
	if err := tx.QueryRow(ctx, `SELECT name FROM agent WHERE id = $1 AND workspace_id = $2`, agentID, ws).Scan(&agentName); err != nil {
		return e.fail(ctx, tx, runID, node.ID, "o agente a mencionar não existe neste workspace")
	}
	marker := "flow-step:" + util.UUIDToString(nodeRunID)
	content := fmt.Sprintf("[@%s](mention://agent/%s) %s\n\n<!-- %s -->", agentName, util.UUIDToString(agentID), text, marker)
	commented := []string{}
	for _, c := range children {
		if c.Status == "cancelled" {
			continue // nothing to schedule
		}
		if err := e.CommentOnIssue(ctx, IssueComment{WorkspaceID: ws, IssueID: c.ID, AgentID: agentID, AuthorID: createdBy, Content: content, Marker: marker}); err != nil {
			return fmt.Errorf("comment on %s: %w", util.UUIDToString(c.ID), err)
		}
		commented = append(commented, util.UUIDToString(c.ID))
	}
	return e.complete(ctx, tx, runID, nodeRunID, map[string]any{"comentadas": len(commented), "issues": commented}, next)
}

func (e *FlowEngine) startAgent(ctx context.Context, tx pgx.Tx, runID, nodeRunID, ws, agentID, createdBy pgtype.UUID, node FlowNode, scope flowScope, flowName string) error {
	prompt, err := scope.render(node.Prompt)
	if err != nil {
		return e.fail(ctx, tx, runID, node.ID, err.Error())
	}
	// The node run row must be durable before the issue exists, otherwise a
	// crash in between would lose the marker and create a second issue.
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = to_jsonb($2::text) WHERE id = $1`, nodeRunID, prompt); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	marker := "flow-step:" + util.UUIDToString(nodeRunID)
	var issueID pgtype.UUID
	err = e.Pool.QueryRow(ctx, `SELECT id FROM issue WHERE workspace_id = $1 AND description LIKE '%' || $2 || '%' LIMIT 1`, ws, marker).Scan(&issueID)
	if errors.Is(err, pgx.ErrNoRows) {
		issueID, err = e.CreateIssue(ctx, AgentIssue{
			WorkspaceID: ws, AgentID: agentID, CreatorID: createdBy,
			Title:       fmt.Sprintf("[%s] %s", flowName, node.ID),
			Description: prompt + "\n\n---\nEtapa de um fluxo automatizado. O texto final da sua resposta é a saída desta etapa; se ela tiver campos, responda só com um objeto JSON.\n" + marker,
		})
	}
	if err != nil {
		_, uerr := e.Pool.Exec(ctx, `
			WITH n AS (UPDATE ext_flow_node_run SET status = 'failed', error = $3, completed_at = now() WHERE id = $2)
			UPDATE ext_flow_run SET status = 'failed', error = $3, completed_at = now() WHERE id = $1 AND status = 'running'`,
			runID, nodeRunID, "não foi possível criar a tarefa: "+err.Error())
		return errors.Join(err, uerr)
	}
	_, err = e.Pool.Exec(ctx, `UPDATE ext_flow_node_run SET issue_id = $2 WHERE id = $1 AND issue_id IS NULL`, nodeRunID, issueID)
	return err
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

func (e *FlowEngine) scope(ctx context.Context, tx pgx.Tx, runID pgtype.UUID, input []byte) (flowScope, error) {
	var entrada any
	if err := json.Unmarshal(input, &entrada); err != nil {
		return nil, fmt.Errorf("decode run input: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT node_id, output FROM ext_flow_node_run WHERE run_id = $1 AND status = 'completed'`, runID)
	if err != nil {
		return nil, fmt.Errorf("load node outputs: %w", err)
	}
	defer rows.Close()
	nodes := map[string]any{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var output any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &output); err != nil {
				return nil, fmt.Errorf("decode node output: %w", err)
			}
		}
		nodes[id] = map[string]any{"saida": output}
	}
	return flowScope{"entrada": entrada, "nos": nodes}, rows.Err()
}

func (e *FlowEngine) complete(ctx context.Context, tx pgx.Tx, runID, nodeRunID pgtype.UUID, output any, next string) error {
	raw, err := json.Marshal(output)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'completed', output = $2, completed_at = now() WHERE id = $1`, nodeRunID, raw); err != nil {
		return err
	}
	// Only test runs carry their own graph. They end at a dead end, since a
	// draft may be unfinished, and pause between nodes while in step mode.
	if _, err := tx.Exec(ctx, `
		UPDATE ext_flow_run SET current_node = $2,
		  status = CASE WHEN graph IS NULL THEN status WHEN $2 = '' THEN 'completed' WHEN step_mode THEN 'paused' ELSE status END,
		  completed_at = CASE WHEN graph IS NOT NULL AND $2 = '' THEN now() END
		WHERE id = $1`, runID, next); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (e *FlowEngine) fail(ctx context.Context, tx pgx.Tx, runID pgtype.UUID, nodeID, msg string) error {
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET status = 'failed', error = $3, completed_at = now() WHERE run_id = $1 AND node_id = $2`, runID, nodeID, msg); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_run SET status = 'failed', error = $2, completed_at = now() WHERE id = $1`, runID, msg); err != nil {
		return err
	}
	return tx.Commit(ctx)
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
