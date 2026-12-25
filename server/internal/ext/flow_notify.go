// E-mail notifications of finished flow runs. The notifier reads finished runs
// from the database instead of hooking every place a run can end, and runs apart
// from the executor so a slow mail server never delays a flow.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/util"
)

const (
	notifyMaxAttempts = 5
	maxRecipients     = 20
	maxErrorRunes     = 500
)

// FlowNotifier e-mails the result of finished runs to the members a flow lists.
type FlowNotifier struct {
	Pool *pgxpool.Pool
	// Send delivers one HTML message. Injected by the router: this package cannot
	// import the service layer.
	Send func(to, subject, html string) error
	// AppURL is the public address of the web app, used to link to the run.
	AppURL string
}

// Run ticks the notifier until ctx is cancelled.
func (n *FlowNotifier) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := n.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("flows: notification tick failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick sends what is due. Test runs, loop items, sub-flows and cancelled runs
// are never reported.
func (n *FlowNotifier) Tick(ctx context.Context) error {
	for range 50 {
		job, err := n.claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim notification: %w", err)
		}
		if err := n.deliver(ctx, job); err != nil {
			// The claim already scheduled the next attempt.
			slog.Warn("flows: notification not sent", "run_id", util.UUIDToString(job.runID), "attempt", job.attempt, "error", err)
		}
	}
	return nil
}

type notifyJob struct {
	runID, workspaceID, flowID pgtype.UUID
	attempt                    int
}

// claim takes one due run and schedules its next attempt before anything is
// sent, so a crash or a second replica cannot send it in a tight loop. A failed
// run waits for its open steps to be stopped, up to two minutes.
func (n *FlowNotifier) claim(ctx context.Context) (notifyJob, error) {
	var job notifyJob
	err := n.Pool.QueryRow(ctx, `
		WITH due AS (
		  SELECT r.id FROM ext_flow f
		  JOIN ext_flow_run r ON r.flow_id = f.id AND r.completed_at > f.notify_since
		  WHERE r.parent_run_id IS NULL AND r.trigger <> 'test'
		    AND ((r.status = 'completed' AND f.notify_on_success) OR (r.status = 'failed' AND f.notify_on_failure))
		    AND (r.notify_for IS DISTINCT FROM r.completed_at OR (NOT r.notify_done AND r.notify_next_at <= now()))
		    AND (r.completed_at < now() - interval '2 minutes' OR NOT EXISTS (
		      SELECT 1 FROM ext_flow_node_run s WHERE s.run_id = r.id AND s.status IN ('running', 'waiting_approval')))
		  ORDER BY r.completed_at
		  LIMIT 1
		  FOR UPDATE OF r SKIP LOCKED)
		UPDATE ext_flow_run r SET
		  notify_attempts = CASE WHEN r.notify_for IS DISTINCT FROM r.completed_at THEN 1 ELSE r.notify_attempts + 1 END,
		  notify_sent = CASE WHEN r.notify_for IS DISTINCT FROM r.completed_at THEN '{}' ELSE r.notify_sent END,
		  notify_done = FALSE,
		  notify_for = r.completed_at,
		  notify_next_at = now() + CASE WHEN r.notify_for IS DISTINCT FROM r.completed_at THEN interval '1 minute'
		    ELSE make_interval(mins => (5 ^ LEAST(r.notify_attempts, 3))::int) END
		FROM due WHERE r.id = due.id
		RETURNING r.id, r.workspace_id, r.flow_id, r.notify_attempts`).Scan(&job.runID, &job.workspaceID, &job.flowID, &job.attempt)
	return job, err
}

// runReport is what one message says about a run. It carries no inputs or
// outputs: those may hold customer data and stay behind the login.
type runReport struct {
	FlowName, Status, Trigger, Error, FailedNode, Link string
	Started, Finished                                  time.Time
	Steps                                              []reportStep
}

type reportStep struct {
	NodeID  string `json:"node_id"`
	Status  string `json:"status"`
	Error   string `json:"error"`
	Attempt int    `json:"attempt"`
}

func (n *FlowNotifier) deliver(ctx context.Context, job notifyJob) error {
	var report runReport
	var steps []byte
	var slug string
	if err := n.Pool.QueryRow(ctx, `
		SELECT f.name, r.status, r.trigger, r.error, r.current_node, r.created_at, r.completed_at, w.slug,
		  COALESCE((SELECT jsonb_agg(jsonb_build_object('node_id', s.node_id, 'status', s.status, 'error', s.error,
		    'attempt', s.attempt) ORDER BY s.started_at) FROM ext_flow_node_run s WHERE s.run_id = r.id), '[]')
		FROM ext_flow_run r
		JOIN ext_flow f ON f.id = r.flow_id
		JOIN workspace w ON w.id = r.workspace_id
		WHERE r.id = $1 AND r.completed_at IS NOT NULL`, job.runID).Scan(&report.FlowName, &report.Status, &report.Trigger,
		&report.Error, &report.FailedNode, &report.Started, &report.Finished, &slug, &steps); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // deleted or retried since it was claimed
		}
		return fmt.Errorf("read run: %w", err)
	}
	if err := json.Unmarshal(steps, &report.Steps); err != nil {
		return fmt.Errorf("decode steps: %w", err)
	}
	if n.AppURL != "" {
		report.Link = strings.TrimRight(n.AppURL, "/") + "/" + slug + "/settings?tab=ext-flows"
	}

	// Members are read at send time: whoever left the workspace gets nothing.
	rows, err := n.Pool.Query(ctx, `
		SELECT u.id, u.email FROM ext_flow f
		JOIN member m ON m.workspace_id = f.workspace_id AND m.user_id = ANY(f.notify_recipients)
		JOIN "user" u ON u.id = m.user_id
		JOIN ext_flow_run r ON r.id = $2
		WHERE f.id = $1 AND NOT (u.id = ANY(r.notify_sent))`, job.flowID, job.runID)
	if err != nil {
		return fmt.Errorf("list recipients: %w", err)
	}
	type recipient struct {
		ID    pgtype.UUID
		Email string
	}
	recipients, err := pgx.CollectRows(rows, pgx.RowToStructByPos[recipient])
	if err != nil {
		return fmt.Errorf("read recipients: %w", err)
	}

	subject, body := report.render()
	var failures []error
	for _, to := range recipients {
		if err := n.Send(to.Email, subject, body); err != nil {
			failures = append(failures, err)
			continue
		}
		if _, err := n.Pool.Exec(ctx, `UPDATE ext_flow_run SET notify_sent = array_append(notify_sent, $2) WHERE id = $1`, job.runID, to.ID); err != nil {
			return fmt.Errorf("record recipient: %w", err)
		}
	}
	if len(failures) == 0 || job.attempt >= notifyMaxAttempts {
		if _, err := n.Pool.Exec(ctx, `UPDATE ext_flow_run SET notify_done = TRUE WHERE id = $1`, job.runID); err != nil {
			return fmt.Errorf("close notification: %w", err)
		}
	}
	return errors.Join(failures...)
}

var (
	reportTriggers = map[string]string{"manual": "manual", "schedule": "agenda", "webhook": "webhook"}
	reportStatuses = map[string]string{"completed": "concluído", "failed": "falhou", "skipped": "não executado",
		"cancelled": "interrompido", "running": "em andamento", "waiting_approval": "aguardando aprovação"}
)

func label(labels map[string]string, key string) string {
	if v, ok := labels[key]; ok {
		return v
	}
	return key
}

var (
	httpAnswerBody = regexp.MustCompile(`(o servidor respondeu \d{3}):(?s:.*)`)
	urlQuery       = regexp.MustCompile(`(https?://[^\s"'?#]+)[?#][^\s"']*`)
)

// safeError prepares a node error for e-mail: the body a server answered with is
// node output, and a query string often carries a token, so both are left out.
// The full message stays on the run, behind the login.
func safeError(s string) string {
	s = httpAnswerBody.ReplaceAllString(s, "$1")
	s = urlQuery.ReplaceAllString(s, "$1")
	if r := []rune(s); len(r) > maxErrorRunes {
		return string(r[:maxErrorRunes]) + "…"
	}
	return s
}

// render builds the subject and the HTML body. Every value written by users or
// nodes is escaped.
func (r runReport) render() (subject, body string) {
	ok := r.Status == "completed"
	headline := "Fluxo concluído com sucesso"
	if !ok {
		headline = "Fluxo falhou"
	}
	name := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, r.FlowName)
	if runes := []rune(name); len(runes) > 80 {
		name = string(runes[:80]) + "…"
	}
	subject = headline + ": " + name

	zone, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		zone = time.UTC
	}
	const layout = "02/01/2006 15:04:05 MST"
	e := html.EscapeString
	var b strings.Builder
	b.WriteString(`<div style="font-family: sans-serif; max-width: 640px; margin: 0 auto;">`)
	fmt.Fprintf(&b, "<h2>%s</h2><p><strong>Fluxo:</strong> %s<br><strong>Disparo:</strong> %s<br>", e(headline), e(r.FlowName), e(label(reportTriggers, r.Trigger)))
	fmt.Fprintf(&b, "<strong>Início:</strong> %s<br><strong>Fim:</strong> %s<br><strong>Duração:</strong> %s</p>",
		r.Started.In(zone).Format(layout), r.Finished.In(zone).Format(layout), r.Finished.Sub(r.Started).Round(time.Second))
	if !ok {
		if r.FailedNode != "" {
			fmt.Fprintf(&b, "<p><strong>Etapa que falhou:</strong> %s</p>", e(r.FailedNode))
		}
		fmt.Fprintf(&b, `<p style="background: #fdecec; padding: 12px; border-radius: 6px; white-space: pre-wrap;">%s</p>`, e(safeError(r.Error)))
	}
	b.WriteString(`<h3>Etapas</h3><table style="border-collapse: collapse; width: 100%;">`)
	const cell = `<td style="border-bottom: 1px solid #ddd; padding: 6px; vertical-align: top;">`
	for _, s := range r.Steps {
		status := label(reportStatuses, s.Status)
		if s.Status == "completed" && s.Error != "" {
			status = "falhou (tratado)"
		}
		if s.Attempt > 0 {
			status = fmt.Sprintf("%s, após %d tentativas", status, s.Attempt+1)
		}
		fmt.Fprintf(&b, "<tr>%s%s</td>%s%s</td>%s%s</td></tr>", cell, e(s.NodeID), cell, e(status), cell, e(safeError(s.Error)))
	}
	b.WriteString("</table>")
	if r.Link != "" {
		fmt.Fprintf(&b, `<p><a href="%s">Abrir os fluxos no Multica</a></p>`, e(r.Link))
	}
	b.WriteString(`<p style="color: #666; font-size: 13px;">As entradas e saídas das etapas não são enviadas por e-mail.</p></div>`)
	return subject, b.String()
}

// FlowNotify is the e-mail setting of a flow.
type FlowNotify struct {
	OnSuccess    bool     `json:"on_success"`
	OnFailure    bool     `json:"on_failure"`
	RecipientIDs []string `json:"recipient_ids"`
}

func (a *API) updateNotifications(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in FlowNotify
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	recipients := []pgtype.UUID{}
	seen := []string{}
	for _, raw := range in.RecipientIDs {
		user, err := util.ParseUUID(raw)
		if err != nil {
			respondError(w, http.StatusBadRequest, "invalid recipient")
			return
		}
		if key := util.UUIDToString(user); !slices.Contains(seen, key) {
			seen = append(seen, key)
			recipients = append(recipients, user)
		}
	}
	enabled := in.OnSuccess || in.OnFailure
	switch {
	case len(recipients) > maxRecipients:
		respondError(w, http.StatusUnprocessableEntity, fmt.Sprintf("escolha no máximo %d destinatários", maxRecipients))
		return
	case enabled && len(recipients) == 0:
		respondError(w, http.StatusUnprocessableEntity, "escolha pelo menos um destinatário")
		return
	}
	var members int
	if err := a.DB.QueryRow(r.Context(), `SELECT count(*) FROM member WHERE workspace_id = $1 AND user_id = ANY($2)`, ws, recipients).Scan(&members); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to check recipients")
		return
	}
	if members != len(recipients) {
		respondError(w, http.StatusUnprocessableEntity, "só membros do workspace podem receber os avisos")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_flow SET notify_on_success = $3, notify_on_failure = $4, notify_recipients = $5,
		  notify_since = CASE WHEN NOT $6 THEN NULL WHEN notify_since IS NULL THEN now() ELSE notify_since END
		WHERE workspace_id = $1 AND id = $2`, ws, id, in.OnSuccess, in.OnFailure, recipients, enabled)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save notifications")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "flow not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
