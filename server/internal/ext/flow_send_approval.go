// The send_approval flow node: moves the posts of an agent step to external
// review and sends the client one WhatsApp link for them, together with the
// other posts of the project that are still waiting to be sent.
//
// It holds the posts for a grouping window and for business hours, so several
// flows of one client end up in one message. There is no queue table: a post is
// "not sent" while it has no live link, and whichever node fires first takes
// every such post of the project.
package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

const (
	defaultGroupMinutes = 30
	maxGroupMinutes     = 24 * 60
	// sendingMarker stays on rows whose message never left, so they are sent again.
	sendingMarker = "envio interrompido"
)

// groupWindow is how long the node waits for other posts of the project.
func groupWindow(n FlowNode) (time.Duration, error) {
	value := strings.TrimSpace(n.Value)
	if value == "" {
		return defaultGroupMinutes * time.Minute, nil
	}
	minutes, err := strconv.Atoi(value)
	if err != nil || minutes < 0 || minutes > maxGroupMinutes {
		return 0, fmt.Errorf("no nó %q, a espera por outros posts vai de 0 a %d minutos", n.ID, maxGroupMinutes)
	}
	return time.Duration(minutes) * time.Minute, nil
}

// checkSendApproval validates a send_approval node.
func (g FlowGraph) checkSendApproval(n FlowNode) error {
	src, ok := g.node(strings.TrimSpace(n.Field))
	if !ok || src.Type != NodeAgent {
		return fmt.Errorf("escolha, no nó %q, o passo de agente que cria os posts em sub-issues", n.ID)
	}
	_, err := groupWindow(n)
	return err
}

// unsentPost is a post with no live link for its current content.
type unsentPost struct {
	linkPost
	project pgtype.UUID
}

// linkState says what already happened to this exact content of a post.
func linkState(ctx context.Context, tx pgx.Tx, ws, issue pgtype.UUID, hash string) (sent, answered bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT
		  COALESCE(bool_or(status = 'pending' AND expires_at > now() AND (sent_at IS NOT NULL OR send_error = '')), false),
		  COALESCE(bool_or(status IN ('approved', 'changes_requested', 'rejected')), false)
		FROM ext_client_approval WHERE workspace_id = $1 AND issue_id = $2 AND content_hash = $3`,
		ws, issue, hash).Scan(&sent, &answered)
	return sent, answered, err
}

// otherUnsent are the posts of a project that wait in external review without a
// link. Posts whose time has passed, or that are not ready, are left out: a
// forgotten issue must not reach the client.
func otherUnsent(ctx context.Context, tx pgx.Tx, ws, project pgtype.UUID, skip []pgtype.UUID, now time.Time) ([]linkPost, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, status, title, COALESCE(description, '') FROM issue
		WHERE workspace_id = $1 AND project_id = $2 AND status = $3 AND NOT (id = ANY($4))
		ORDER BY created_at, id LIMIT 200`, ws, project, externalReview, skip)
	if err != nil {
		return nil, err
	}
	issues, err := pgx.CollectRows(rows, pgx.RowToStructByPos[childIssue])
	if err != nil {
		return nil, err
	}
	var out []linkPost
	for _, c := range issues {
		block, err := ParsePostBlock(c.Description)
		if err != nil || !block.PublishAt.After(now) {
			continue
		}
		content, reason, err := postReadiness(ctx, tx, ws, c.ID, c.Description)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			continue
		}
		sent, answered, err := linkState(ctx, tx, ws, c.ID, content.hash())
		if err != nil {
			return nil, err
		}
		if !sent && !answered {
			out = append(out, linkPost{issue: c.ID, hash: content.hash()})
		}
	}
	return out, nil
}

// syncChildren refreshes from Figma the art of the posts the node may send. A
// post the client already approved as it is stays untouched.
func (e *FlowEngine) syncChildren(ctx context.Context, tx pgx.Tx, run flowRun, children []childIssue) error {
	var issues []pgtype.UUID
	for _, c := range children {
		if c.Status == "cancelled" || c.Status == "published" {
			continue
		}
		content, reason, err := postReadiness(ctx, tx, run.ws, c.ID, c.Description)
		if err != nil {
			return err
		}
		if reason == "" {
			approved, err := isApproved(ctx, tx, run.ws, c.ID, content.hash())
			if err != nil {
				return err
			}
			if approved {
				continue
			}
		}
		issues = append(issues, c.ID)
	}
	_, err := e.Art.Sync(ctx, run.ws, run.createdBy, issues)
	return err
}

// sendApproval runs a send_approval node.
func (e *FlowEngine) sendApproval(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode, step stepRecord) (stepResult, error) {
	window, err := groupWindow(node)
	if err != nil {
		return failed(err.Error()), nil
	}
	children, failure, err := sourceChildren(ctx, tx, run.id, run.ws, node.Field)
	if err != nil {
		return stepResult{}, err
	}
	if failure != "" {
		return failed(failure), nil
	}
	if !childrenFinished(children) {
		return stepResult{}, nil
	}
	if !run.test && (e.Hermes == nil || e.SendToReview == nil) {
		return failed("o envio pelo WhatsApp não está configurado no servidor"), nil
	}

	// Locks the projects in a fixed order, so two runs never send the same post.
	projects := []string{}
	own := map[pgtype.UUID]pgtype.UUID{}
	for _, c := range children {
		var project pgtype.UUID
		if err := tx.QueryRow(ctx, `SELECT project_id FROM issue WHERE id = $1 AND workspace_id = $2`, c.ID, run.ws).Scan(&project); err != nil {
			return stepResult{}, fmt.Errorf("read project: %w", err)
		}
		own[c.ID] = project
		if project.Valid && !slices.Contains(projects, util.UUIDToString(project)) {
			projects = append(projects, util.UUIDToString(project))
		}
	}
	slices.Sort(projects)
	for _, p := range projects {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ext_send_approval:' || $1::text, 0))`, p); err != nil {
			return stepResult{}, fmt.Errorf("lock project: %w", err)
		}
	}

	var input struct {
		Until time.Time `json:"ate"`
	}
	if len(step.Input) > 0 {
		if err := json.Unmarshal(step.Input, &input); err != nil {
			return stepResult{}, fmt.Errorf("decode wait: %w", err)
		}
	}
	// On its first look, which follows the internal approval: what is in Figma
	// now is what goes to the client.
	if input.Until.IsZero() && !run.test && e.Art != nil {
		// Any failure stops the node: retried on every tick, it would call
		// Figma until the rate limit.
		if err := e.syncChildren(ctx, tx, run, children); err != nil {
			msg := userMessage(err)
			if msg == "" {
				slog.Error("flows: figma sync failed", "run_id", util.UUIDToString(run.id), "error", err)
				msg = "erro no servidor ao gravar a arte"
			}
			return failed("não consegui atualizar a arte pelo Figma: " + msg + ". Corrija e rode o nó de novo."), nil
		}
	}

	var pending []unsentPost
	var problems []string
	already := 0
	for _, c := range children {
		if c.Status == "cancelled" || c.Status == "published" {
			continue
		}
		content, reason, err := postReadiness(ctx, tx, run.ws, c.ID, c.Description)
		if err != nil {
			return stepResult{}, err
		}
		if reason == "" && !own[c.ID].Valid {
			reason = "a issue precisa estar no projeto do cliente"
		}
		if reason != "" {
			problems = append(problems, fmt.Sprintf("%q: %s", c.Title, reason))
			continue
		}
		sent, _, err := linkState(ctx, tx, run.ws, c.ID, content.hash())
		if err != nil {
			return stepResult{}, err
		}
		approved, err := isApproved(ctx, tx, run.ws, c.ID, content.hash())
		if err != nil {
			return stepResult{}, err
		}
		if sent || approved {
			already++
			continue
		}
		pending = append(pending, unsentPost{linkPost: linkPost{issue: c.ID, hash: content.hash()}, project: own[c.ID]})
	}
	if len(problems) > 0 {
		return failed("corrija estes posts e rode o nó de novo: " + strings.Join(problems, "; ")), nil
	}
	output := map[string]any{"enviados": 0, "ja_enviados": already, "links": 0, "contato": "", "simulado": run.test}
	if len(pending) == 0 {
		return finished(output), nil
	}
	if run.test {
		output["enviados"] = len(pending)
		return finished(output), nil
	}

	// Fails now, not after the wait, when the project has nobody to send to.
	type contact struct{ name, phone string }
	contacts := map[pgtype.UUID]contact{}
	for _, p := range pending {
		name, phone, reason, err := approvalContact(ctx, tx, run.ws, p.project, pgtype.UUID{})
		if err != nil {
			return stepResult{}, err
		}
		if reason != "" {
			return failed(reason), nil
		}
		contacts[p.project] = contact{name, phone}
	}
	// In review from now on, so another node of the project can take them along.
	for _, p := range pending {
		if err := e.SendToReview(ctx, run.ws, p.issue); err != nil {
			return stepResult{}, err
		}
	}

	now := e.now()
	if input.Until.IsZero() {
		input.Until = now.Add(window).UTC().Truncate(time.Second)
		if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1`, step.ID, input); err != nil {
			return stepResult{}, err
		}
	}
	if now.Before(input.Until) || !businessHours(now) {
		return stepResult{}, nil
	}

	ids := make([]pgtype.UUID, len(children))
	for i, c := range children {
		ids[i] = c.ID
	}
	links, sent := 0, 0
	for project, person := range contacts {
		var posts []linkPost
		for _, p := range pending {
			if p.project == project {
				posts = append(posts, p.linkPost)
			}
		}
		others, err := otherUnsent(ctx, tx, run.ws, project, ids, now)
		if err != nil {
			return stepResult{}, err
		}
		for chunk := range slices.Chunk(append(posts, others...), maxBatchPosts) {
			// Written outside the run's transaction: once the message leaves, the
			// record must survive a rollback or it would be sent twice.
			token, err := insertBatchLink(ctx, e.Pool, batchLink{ws: run.ws, project: project, user: run.createdBy, name: person.name, phone: person.phone, sendError: sendingMarker, posts: chunk})
			if err != nil {
				return stepResult{}, fmt.Errorf("save link: %w", err)
			}
			batch := ApprovalBatch{Path: "/api/ext-approval/" + token, Count: len(chunk), ContactName: person.name, ContactPhone: person.phone}
			deliverBatch(ctx, e.Pool, e.Hermes, &batch, tokenHash(token))
			if batch.SendError != "" {
				return failed("o WhatsApp não foi enviado: " + batch.SendError + ". Rode o nó de novo."), nil
			}
			links++
			sent += len(chunk)
			output["contato"] = person.name
		}
	}
	output["enviados"], output["links"] = sent, links
	return finished(output), nil
}
