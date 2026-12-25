// Tests of the WhatsApp delivery and reminder. The database test needs
// DATABASE_URL.
package ext

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeHermes checks the signature the way Hermes does and records messages.
func fakeHermes(t *testing.T, fail *bool, sent *[]map[string]string) *Hermes {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte("s3cret"))
		mac.Write(body)
		if r.Header.Get("X-Webhook-Signature") != hex.EncodeToString(mac.Sum(nil)) || r.Header.Get("X-Request-ID") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if *fail {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var msg map[string]string
		_ = json.Unmarshal(body, &msg)
		*sent = append(*sent, msg)
		_, _ = w.Write([]byte(`{"status":"delivered"}`))
	}))
	t.Cleanup(srv.Close)
	return &Hermes{URL: srv.URL, Secret: "s3cret", PublicURL: "https://app.test"}
}

func TestBusinessHours(t *testing.T) {
	for at, want := range map[string]bool{
		"2026-12-28T12:00:00Z": true,  // Monday 9h in São Paulo
		"2026-12-28T11:59:00Z": false, // Monday 8h59
		"2026-12-28T21:00:00Z": false, // Monday 18h
		"2026-12-26T15:00:00Z": false, // Saturday
	} {
		when, _ := time.Parse(time.RFC3339, at)
		if businessHours(when) != want {
			t.Errorf("businessHours(%s) = %v", at, !want)
		}
	}
}

func TestClientApprovalSendAndReminder(t *testing.T) {
	s := newSocialHarness(t, "IG1")
	ctx := context.Background()
	project := uuid.New()
	issue := s.child("post", "in_review", postBlock(time.Now().Add(30*24*time.Hour), ""))
	s.attach(issue, "image/jpeg")
	s.seedRows(`UPDATE issue SET project_id = $2 WHERE id = $1`, issue, project)
	s.seedRows(`INSERT INTO project_resource (workspace_id, project_id, resource_type, resource_ref) VALUES ($1, $2, 'contact', '{"name":"Ana Souza","phone":"5511999999999"}')`, s.ws, project)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM project_resource WHERE workspace_id = $1`, s.ws)
		_, _ = s.pool.Exec(ctx, `DELETE FROM ext_client_approval WHERE workspace_id = $1`, s.ws)
	})
	var fail bool
	var sent []map[string]string
	hermes := fakeHermes(t, &fail, &sent)
	body := `{"issue_id":"` + uuid.UUID(issue.Bytes).String() + `","send":true}`
	create := func(api *API) (int, ClientApproval) {
		w := s.request(api.createClientApproval, http.MethodPost, body)
		var out ClientApproval
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	if code, _ := create(&API{DB: s.pool, Flags: approvalFlags()}); code != http.StatusUnprocessableEntity {
		t.Fatalf("send without Hermes: %d", code)
	}
	api := &API{DB: s.pool, Flags: approvalFlags(), Hermes: hermes}

	// A failed send keeps the link, so the team can send it by hand.
	fail = true
	code, link := create(api)
	if code != http.StatusCreated || link.SentAt != nil || link.SendError == "" || link.Path == "" {
		t.Fatalf("failed send: %d %+v", code, link)
	}
	fail = false
	code, link = create(api)
	if code != http.StatusCreated || link.SentAt == nil || link.SendError != "" {
		t.Fatalf("send: %d %+v", code, link)
	}
	if len(sent) != 1 || sent[0]["phone"] != "5511999999999" || !strings.Contains(sent[0]["message"], "Olá, Ana!") || !strings.Contains(sent[0]["message"], "https://app.test"+link.Path) {
		t.Fatalf("message: %+v", sent)
	}

	// The next weekday at noon, at least a day later.
	later := time.Now().In(saoPaulo).Add(48 * time.Hour)
	later = time.Date(later.Year(), later.Month(), later.Day(), 12, 0, 0, 0, saoPaulo)
	for !businessHours(later) {
		later = later.Add(24 * time.Hour)
	}
	tick := func(at time.Time) {
		if err := (&ApprovalReminder{DB: s.pool, Hermes: hermes, Now: func() time.Time { return at }}).Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if now := time.Now(); businessHours(now) {
		tick(now)
		if len(sent) != 1 {
			t.Fatalf("reminded too early: %+v", sent)
		}
	}
	tick(later)
	tick(later.Add(time.Hour))
	if len(sent) != 2 || strings.Contains(sent[1]["message"], "http") {
		t.Fatalf("exactly one reminder: %+v", sent)
	}

	// A post that changed is not reminded about.
	_, link = create(api)
	s.attach(issue, "image/png")
	tick(later)
	var reason string
	if err := s.pool.QueryRow(ctx, `SELECT send_error FROM ext_client_approval WHERE id = $1`, link.ID).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 3 || !strings.Contains(reason, "o post mudou") {
		t.Fatalf("changed post: %d messages, %q", len(sent), reason)
	}
}
