// The send_approval flow node: sends the client one WhatsApp link for the posts
// of an agent step that a person moved to external review, together with the
// other posts of the project in that status. It never moves a post there itself,
// and stays running until every post of the step was sent or closed, so posts
// that are ready later go out in a later link.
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

// stillToSend reports whether the run must keep waiting for a post that is not
// in external review: it is still open and the client never got a link for it.
func stillToSend(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, c childIssue) (bool, error) {
	switch c.Status {
	case externalReview, "done", "published", "cancelled":
		return false, nil
	}
	var sent bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ext_client_approval
		WHERE workspace_id = $1 AND issue_id = $2 AND sent_at IS NOT NULL)`, ws, c.ID).Scan(&sent)
	return !sent, err
}

// needsArt are the posts the next link may carry, the only ones worth a call to
// Figma: those without a link or an answer for their current content.
func needsArt(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, children []childIssue) ([]childIssue, error) {
	var out []childIssue
	for _, c := range children {
		content, reason, err := postReadiness(ctx, tx, ws, c.ID, c.Description)
		if err != nil {
			return nil, err
		}
		if reason == "" {
			sent, _, err := linkState(ctx, tx, ws, c.ID, content.hash())
			if err != nil {
				return nil, err
			}
			approved, err := isApproved(ctx, tx, ws, c.ID, content.hash())
			if err != nil {
				return nil, err
			}
			if sent || approved {
				continue
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// syncChildren refreshes from Figma the art of the posts about to be sent.
func (e *FlowEngine) syncChildren(ctx context.Context, tx pgx.Tx, run flowRun, children []childIssue) error {
	issues := make([]pgtype.UUID, len(children))
	for i, c := range children {
		issues[i] = c.ID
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
	// A test run sends nothing, so it must not wait for a person.
	if run.test && !childrenFinished(children) {
		return stepResult{}, nil
	}
	if !run.test && e.Hermes == nil {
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

	// Until ends the grouping window of the next link; the counters add up the
	// links already sent by this step.
	var input struct {
		Until   time.Time `json:"ate"`
		Sent    int       `json:"enviados"`
		Links   int       `json:"links"`
		Contact string    `json:"contato"`
	}
	if len(step.Input) > 0 {
		if err := json.Unmarshal(step.Input, &input); err != nil {
			return stepResult{}, fmt.Errorf("decode wait: %w", err)
		}
	}
	ready := children
	waiting := 0
	if !run.test {
		ready = nil
		for _, c := range children {
			if c.Status == externalReview {
				ready = append(ready, c)
				continue
			}
			open, err := stillToSend(ctx, tx, run.ws, c)
			if err != nil {
				return stepResult{}, err
			}
			if open {
				waiting++
			}
		}
	}
	var art []childIssue
	if input.Until.IsZero() && !run.test && e.Art != nil {
		if art, err = needsArt(ctx, tx, run.ws, ready); err != nil {
			return stepResult{}, err
		}
	}
	// When the window opens: what is in Figma now is what goes to the client.
	if len(art) > 0 {
		// Any failure stops the node: retried on every tick, it would call
		// Figma until the rate limit.
		if err := e.syncChildren(ctx, tx, run, art); err != nil {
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
	for _, c := range ready {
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
	output := map[string]any{"enviados": input.Sent, "ja_enviados": max(already-input.Sent, 0), "links": input.Links, "contato": input.Contact, "simulado": run.test}
	// hold keeps the step running, with the window and counters it has so far.
	hold := func() (stepResult, error) {
		_, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1`, step.ID, input)
		return stepResult{}, err
	}
	if len(pending) == 0 {
		if waiting == 0 {
			return finished(output), nil
		}
		// The next post to arrive opens a new window.
		if input.Until.IsZero() {
			return stepResult{}, nil
		}
		input.Until = time.Time{}
		return hold()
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
	now := e.now()
	opened := input.Until.IsZero()
	if opened {
		input.Until = now.Add(window).UTC().Truncate(time.Second)
	}
	if now.Before(input.Until) || !businessHours(now) {
		if opened {
			return hold()
		}
		return stepResult{}, nil
	}

	ids := make([]pgtype.UUID, len(children))
	for i, c := range children {
		ids[i] = c.ID
	}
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
			input.Links++
			input.Sent += len(chunk)
			input.Contact = person.name
		}
	}
	output["enviados"], output["links"], output["contato"] = input.Sent, input.Links, input.Contact
	if waiting > 0 {
		input.Until = time.Time{}
		return hold()
	}
	return finished(output), nil
}
