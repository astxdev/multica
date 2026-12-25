package ext

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestSafeErrorLeavesOutAnswerBodiesAndQueryStrings(t *testing.T) {
	got := safeError(`item 2: o servidor respondeu 500: {"cpf":"123"}` + "\nmais dados")
	if got != "item 2: o servidor respondeu 500" {
		t.Errorf("answer body: %q", got)
	}
	got = safeError(`a requisição falhou: Get "https://api.example.com/v1?token=abc": timeout`)
	if got != `a requisição falhou: Get "https://api.example.com/v1": timeout` {
		t.Errorf("query string: %q", got)
	}
}

func TestReportEscapesAndOmitsData(t *testing.T) {
	subject, body := runReport{FlowName: "a\r\n<b>", Status: "failed", Error: "<script>"}.render()
	if strings.ContainsAny(subject, "\r\n") || strings.Contains(body, "<script>") {
		t.Fatalf("unescaped: %q %q", subject, body)
	}
}

func TestFlowNotifierSendsOncePerOutcome(t *testing.T) {
	h := newFlowHarness(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	id := func() pgtype.UUID { return pgtype.UUID{Bytes: uuid.New(), Valid: true} }
	ana, bia, gone := id(), id(), id()
	t.Cleanup(func() {
		_, _ = h.pool.Exec(context.Background(), `DELETE FROM member WHERE workspace_id = $1`, h.ws)
		_, _ = h.pool.Exec(context.Background(), `DELETE FROM workspace WHERE id = $1`, h.ws)
		_, _ = h.pool.Exec(context.Background(), `DELETE FROM "user" WHERE id = ANY($1)`, []pgtype.UUID{ana, bia, gone})
	})
	slug := "n-" + uuid.NewString()
	exec(`INSERT INTO workspace (id, name, slug) VALUES ($1, 'n', $2)`, h.ws, slug)
	for _, u := range []pgtype.UUID{ana, bia, gone} {
		exec(`INSERT INTO "user" (id, name, email) VALUES ($1, 'u', $2)`, u, uuid.NewString()+"@example.test")
	}
	for _, u := range []pgtype.UUID{ana, bia} {
		exec(`INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'member')`, h.ws, u)
	}
	var sent []string
	down := map[string]bool{}
	n := &FlowNotifier{Pool: h.pool, AppURL: "https://app.example.test", Send: func(to, subject, body string) error {
		if down[to] {
			return errors.New("unavailable")
		}
		sent = append(sent, to)
		return nil
	}}
	tick := func(want int) {
		t.Helper()
		sent = nil
		if err := n.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		if len(sent) != want {
			t.Fatalf("want %d messages, got %v", want, sent)
		}
	}
	// Finished before notifications were turned on: never reported.
	exec(`UPDATE ext_flow_run SET status = 'failed', error = 'x', completed_at = now() - interval '1 hour' WHERE id = $1`, h.run)
	exec(`UPDATE ext_flow SET notify_on_failure = TRUE, notify_recipients = $2, notify_since = now() - interval '1 minute' WHERE workspace_id = $1`,
		h.ws, []pgtype.UUID{ana, bia, gone})
	tick(0)

	var biaMail string
	if err := h.pool.QueryRow(ctx, `SELECT email FROM "user" WHERE id = $1`, bia).Scan(&biaMail); err != nil {
		t.Fatal(err)
	}
	down[biaMail] = true
	exec(`UPDATE ext_flow_run SET completed_at = now() WHERE id = $1`, h.run)
	tick(1) // ana; bia fails; a non-member gets nothing
	tick(0) // the retry is not due yet
	down[biaMail] = false
	exec(`UPDATE ext_flow_run SET notify_next_at = now() WHERE id = $1`, h.run)
	tick(1) // only bia
	tick(0)

	// Retried and failed again: a new outcome.
	exec(`UPDATE ext_flow_run SET completed_at = now() + interval '1 second' WHERE id = $1`, h.run)
	tick(2)

	// Success is off, and test runs are never reported.
	exec(`UPDATE ext_flow_run SET status = 'completed', completed_at = now() + interval '2 seconds' WHERE id = $1`, h.run)
	tick(0)
	exec(`UPDATE ext_flow_run SET status = 'failed', trigger = 'test', completed_at = now() + interval '3 seconds' WHERE id = $1`, h.run)
	tick(0)
}
