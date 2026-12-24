// Tests for the HTTP request node: the network guard, templating, credentials,
// and against a real Postgres how the executor sends and records a request.
package ext

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOnlyPublicAddressesMayBeCalled(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "168.63.129.16", "0.0.0.0", "::1", "fd00::1", "fe80::1", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "224.0.0.1"} {
		if publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s must be blocked", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s must be allowed", address)
		}
	}
}

func TestHTTPRequestTemplating(t *testing.T) {
	s := flowScope{"entrada": map[string]any{"nome": `a/b "c"`, "n": 3.0, "url": "https://x.com/p?q=1"}}
	req, err := s.httpRequest(FlowNode{ID: "h", Operator: "POST", Value: "https://api.com/u/{{entrada.nome}}?q={{entrada.nome}}", Headers: "X-Total: {{entrada.n}}", Prompt: `{"nome": "{{entrada.nome}}", "n": "{{entrada.n}}"}`})
	if err != nil {
		t.Fatal(err)
	}
	if req.URL != "https://api.com/u/a%2Fb%20%22c%22?q=a%2Fb+%22c%22" || req.Headers.Get("X-Total") != "3" || req.Body != `{"n":3,"nome":"a/b \"c\""}` || req.Headers.Get("Content-Type") != "application/json" {
		t.Fatalf("%q %v %q", req.URL, req.Headers, req.Body)
	}
	// A URL that is only a variable is used as it is.
	if req, err = s.httpRequest(FlowNode{ID: "h", Value: "{{entrada.url}}"}); err != nil || req.URL != "https://x.com/p?q=1" || req.Method != "GET" {
		t.Fatalf("%+v %v", req, err)
	}
}

func httpGraph(node FlowNode) FlowGraph {
	node.ID, node.Type = "chama", NodeHTTP
	return FlowGraph{
		Nodes: []FlowNode{{ID: "inicio", Type: NodeTrigger}, node, {ID: "fim", Type: NodeOutput, Prompt: "{{nos.chama.saida}}"}},
		Edges: []FlowEdge{{Source: "inicio", Target: "chama"}, {Source: "chama", Target: "fim"}},
	}
}

func TestHTTPNodeValidate(t *testing.T) {
	if err := httpGraph(FlowNode{Value: "https://api.com"}).Validate(); err != nil {
		t.Fatal(err)
	}
	for name, node := range map[string]FlowNode{
		"no url":         {},
		"not http":       {Value: "file:///etc/passwd"},
		"bad method":     {Value: "https://a.com", Operator: "TRACE"},
		"bad header":     {Value: "https://a.com", Headers: "sem-dois-pontos"},
		"bad credential": {Value: "https://a.com", Field: "abc"},
		"sibling ref":    {Value: "https://a.com/{{nos.fim.saida}}"},
	} {
		if httpGraph(node).Validate() == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

// runHTTP drives a flow with one request and returns the finished run.
func runHTTP(t *testing.T, node FlowNode, client *http.Client) (h *parallelHarness, status string) {
	t.Helper()
	h = newParallelHarness(t, httpGraph(node))
	for range 5 {
		e := h.engine()
		e.HTTPClient = client
		if err := e.Advance(context.Background(), h.run); err != nil {
			t.Fatal(err)
		}
	}
	status, _, _ = h.state()
	return h, status
}

func TestHTTPNodeSendsOnceAndReturnsTheAnswer(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"metodo": r.Method, "recebi": string(body)})
	}))
	defer server.Close()
	h, status := runHTTP(t, FlowNode{Operator: "POST", Value: server.URL, Prompt: "{{entrada.texto}}"}, server.Client())
	if status != "completed" || calls != 1 {
		t.Fatalf("%s after %d calls: %q", status, calls, h.output("error"))
	}
	if got := h.output("(output->>'status') || (output->'corpo'->>'recebi')"); got != "200abc" {
		t.Fatalf("output: %s", h.output("output::text"))
	}
}

func TestHTTPNodeFailsOnAnErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "não achei", http.StatusNotFound)
	}))
	defer server.Close()
	h, status := runHTTP(t, FlowNode{Value: server.URL}, server.Client())
	if status != "failed" || !strings.Contains(h.output("error"), "404") || !strings.Contains(h.output("error"), "não achei") {
		t.Fatalf("%s %q", status, h.output("error"))
	}
}

func TestHTTPNodeRefusesTheInternalNetwork(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	// No client of its own: the guarded one.
	h, status := runHTTP(t, FlowNode{Value: server.URL}, nil)
	if status != "failed" || calls != 0 || !strings.Contains(h.output("error"), "rede interna") {
		t.Fatalf("%s, %d calls, %q", status, calls, h.output("error"))
	}
}

func TestHTTPNodeCredentialOnlyReachesItsHost(t *testing.T) {
	t.Setenv(secretsKeyEnv, "test-only-secrets-key-0123456789abcdef")
	box, err := SecretBoxFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("Bearer segredo-123")
	if err != nil {
		t.Fatal(err)
	}
	var got string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("eco: " + got))
	}))
	defer server.Close()
	host, _ := url.Parse(server.URL)

	for _, c := range []struct{ host, want string }{{host.Hostname(), "completed"}, {"api.outro.com", "failed"}} {
		got = ""
		id := uuid.New()
		h := newParallelHarness(t, httpGraph(FlowNode{Value: server.URL, Field: id.String()}))
		t.Cleanup(func() {
			_, _ = h.pool.Exec(context.Background(), `DELETE FROM ext_flow_credential WHERE workspace_id = $1`, h.ws)
		})
		h.seedRows(`INSERT INTO ext_flow_credential (id, workspace_id, name, host, header, value_enc, created_by) VALUES ($1, $2, 'API', $3, 'Authorization', $4, $5)`, id, h.ws, c.host, sealed, uuid.New())
		for range 5 {
			e := h.engine()
			e.HTTPClient = server.Client()
			if err := e.Advance(context.Background(), h.run); err != nil {
				t.Fatal(err)
			}
		}
		status, _, _ := h.state()
		if status != c.want || (c.want == "completed") != (got == "Bearer segredo-123") {
			t.Fatalf("host %s: %s, server saw %q, %q", c.host, status, got, h.output("error"))
		}
		var stored string
		if err := h.pool.QueryRow(context.Background(), `SELECT string_agg(COALESCE(input::text, '') || COALESCE(output::text, ''), '') FROM ext_flow_node_run WHERE run_id = $1`, h.run).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored, "segredo-123") {
			t.Fatalf("the secret must not be stored with the run: %s", stored)
		}
	}
}

func TestHTTPNodeDoesNotResendAfterACrash(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	h := newParallelHarness(t, httpGraph(FlowNode{Operator: "POST", Value: server.URL}))
	advance := func(at time.Time) {
		for range 3 {
			e := h.engine()
			e.HTTPClient = server.Client()
			e.Now = func() time.Time { return at }
			e.Go = func(func()) {} // the server dies before sending or recording
			if err := e.Advance(context.Background(), h.run); err != nil {
				t.Fatal(err)
			}
		}
	}
	advance(time.Now())
	advance(time.Now().Add(time.Hour))
	if status, _, _ := h.state(); status != "failed" || calls != 0 || !strings.Contains(h.output("error"), "confirmar") {
		t.Fatalf("%s, %d calls, %q", status, calls, h.output("error"))
	}
}
