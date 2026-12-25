// Delivery of approval links by WhatsApp. Multica does not talk to WhatsApp
// itself: it posts a signed message to a Hermes webhook route configured with
// deliver_only, which sends the text as is, without a model in between. A link
// with no answer gets one reminder, during business hours.
package ext

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	reminderAfter = 24 * time.Hour
	reminderTick  = time.Minute
	reminderBatch = 10
)

// Hermes sends WhatsApp messages through a Hermes webhook route.
type Hermes struct {
	URL    string
	Secret string
	// PublicURL is the address clients open the approval page on.
	PublicURL string
	Client    *http.Client
}

// HermesFromEnv returns nil when sending is not configured.
func HermesFromEnv() *Hermes {
	h := &Hermes{
		URL:       strings.TrimSpace(os.Getenv("EXT_HERMES_WEBHOOK_URL")),
		Secret:    os.Getenv("EXT_HERMES_WEBHOOK_SECRET"),
		PublicURL: strings.TrimRight(strings.TrimSpace(os.Getenv("MULTICA_APP_URL")), "/"),
	}
	if h.URL == "" || h.Secret == "" || h.PublicURL == "" {
		return nil
	}
	return h
}

// Send delivers one message. messageID makes a repeated request a no-op in
// Hermes. Errors never carry the URL or the message, which holds the link.
func (h *Hermes) Send(ctx context.Context, messageID, phone, message string) error {
	body, err := json.Marshal(map[string]string{"phone": phone, "message": message})
	if err != nil {
		return errors.New("não foi possível montar a mensagem")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("endereço do Hermes inválido")
	}
	mac := hmac.New(sha256.New, []byte(h.Secret))
	mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Request-ID", messageID)

	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		slog.Warn("client approval: Hermes unreachable", "error", err)
		return errors.New("não foi possível falar com o Hermes")
	}
	defer res.Body.Close()
	var out struct {
		Status string `json:"status"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out)
	// A 200 can also mean "ignored", when the route filters events.
	if res.StatusCode != http.StatusOK || (out.Status != "delivered" && out.Status != "duplicate") {
		return fmt.Errorf("o Hermes não entregou a mensagem (HTTP %d)", res.StatusCode)
	}
	return nil
}

func greeting(name string) string {
	if fields := strings.Fields(name); len(fields) > 0 {
		return "Olá, " + fields[0] + "!"
	}
	return "Olá!"
}

func approvalMessage(name, link string) string {
	return greeting(name) + " Seu post está pronto para aprovação: " + link +
		"\n\nPara aprovar ou pedir ajuste, use o link. Respostas por aqui não contam como aprovação."
}

func reminderMessage(name string, batch bool) string {
	if batch {
		return greeting(name) + " Lembrando: ainda há posts aguardando aprovação no link que enviamos acima."
	}
	return greeting(name) + " Lembrando: seu post ainda aguarda aprovação no link que enviamos acima."
}

var saoPaulo = func() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*60*60)
	}
	return loc
}()

// businessHours is Monday to Friday, 9h to 18h in São Paulo.
func businessHours(t time.Time) bool {
	t = t.In(saoPaulo)
	day := t.Weekday()
	return day != time.Saturday && day != time.Sunday && t.Hour() >= 9 && t.Hour() < 18
}

// ApprovalReminder sends the single reminder of unanswered links.
type ApprovalReminder struct {
	DB     db.DBTX
	Hermes *Hermes
	Now    func() time.Time
}

// Run checks for due reminders until ctx ends.
func (m *ApprovalReminder) Run(ctx context.Context) {
	ticker := time.NewTicker(reminderTick)
	defer ticker.Stop()
	for {
		if err := m.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("client approval: reminder failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick claims the due links and reminds each one. A link is claimed before the
// message is sent, so a failure or a restart can lose a reminder but never
// repeats it.
func (m *ApprovalReminder) Tick(ctx context.Context) error {
	now := time.Now()
	if m.Now != nil {
		now = m.Now()
	}
	if !businessHours(now) {
		return nil
	}
	rows, err := m.DB.Query(ctx, `
		UPDATE ext_client_approval SET reminded_at = $1
		WHERE id IN (
			SELECT id FROM ext_client_approval
			WHERE status = 'pending' AND reminded_at IS NULL AND sent_at <= $2 AND expires_at > $1
			ORDER BY sent_at, id LIMIT $3 FOR UPDATE SKIP LOCKED
		)
		RETURNING id, workspace_id, issue_id, contact_name, contact_phone, content_hash, COALESCE(batch_hash, '')`,
		now, now.Add(-reminderAfter), reminderBatch)
	if err != nil {
		return fmt.Errorf("claim reminders: %w", err)
	}
	type due struct {
		ID, Workspace, Issue pgtype.UUID
		Name, Phone, Hash    string
		Batch                string
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil {
		return fmt.Errorf("read reminders: %w", err)
	}
	reminded := map[string]bool{}
	for _, l := range links {
		if l.Batch != "" {
			if reminded[l.Batch] {
				continue
			}
			reminded[l.Batch] = true
			// The other posts of the link are covered by this message.
			if _, err := m.DB.Exec(ctx, `UPDATE ext_client_approval SET reminded_at = $2 WHERE batch_hash = $1 AND reminded_at IS NULL`, l.Batch, now); err != nil {
				return fmt.Errorf("claim batch reminder: %w", err)
			}
		}
		if err := m.remind(ctx, l.ID, l.Workspace, l.Issue, l.Name, l.Phone, l.Hash, l.Batch); err != nil {
			slog.Warn("client approval: reminder not sent", "approval_id", util.UUIDToString(l.ID), "error", err)
			if _, dbErr := m.DB.Exec(ctx, `UPDATE ext_client_approval SET send_error = $2 WHERE id = $1`, l.ID, "lembrete não enviado: "+err.Error()); dbErr != nil {
				return fmt.Errorf("save reminder error: %w", dbErr)
			}
		}
	}
	return nil
}

func (m *ApprovalReminder) remind(ctx context.Context, id, ws, issue pgtype.UUID, name, phone, hash, batch string) error {
	var status string
	if err := m.DB.QueryRow(ctx, `SELECT status FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).Scan(&status); err != nil {
		return errors.New("a issue não foi encontrada")
	}
	if status == "cancelled" {
		return errors.New("a issue está cancelada")
	}
	current, err := currentContentHash(ctx, m.DB, ws, issue)
	if err != nil {
		return errors.New("não foi possível ler o post")
	}
	// The link would answer "outdated", so there is nothing to remind about.
	if current != hash {
		return errors.New("o post mudou")
	}
	// Hermes drops a repeated message id, so a link split between two servers
	// still reminds once.
	messageID := "reminder-" + util.UUIDToString(id)
	if len(batch) >= 32 {
		messageID = "reminder-batch-" + batch[:32]
	}
	return m.Hermes.Send(ctx, messageID, phone, reminderMessage(name, batch != ""))
}
