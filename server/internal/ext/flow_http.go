// The HTTP request node. Requests leave the server, so three rules apply: only
// public addresses can be reached (checked on the resolved IP), a stored
// credential is sent only to the host it was saved for, and a request is never
// sent twice by the executor on its own.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

const (
	httpTimeout    = 30 * time.Second
	httpStaleAfter = 2 * time.Minute
	maxHTTPBody    = 1 << 20
)

var httpMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

var errInternalAddress = errors.New("o endereço aponta para a rede interna, que os fluxos não podem acessar")

// Ranges that net/netip does not classify as private but that still lead inside
// a network or to a cloud provider's internal services.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"), netip.MustParsePrefix("100::/64"),
}

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	return !slices.ContainsFunc(blockedPrefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// guardedHTTPClient checks every connection after the name is resolved, so a
// name pointing inside (or changing its mind between lookups) is refused too.
// The environment's proxy is ignored: it would connect on our behalf.
func guardedHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			if err != nil || !publicAddress(addr.Addr()) {
				return errInternalAddress
			}
			return nil
		},
	}
	return &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true}}
}

// httpCall is one request ready to be sent. It is never persisted: it may hold
// the credential.
type httpCall struct {
	Method, URL, Body string
	Headers           http.Header
	secret            string
}

// httpAnswer is what the sender leaves on the step for the executor.
type httpAnswer struct {
	Output any    `json:"saida,omitempty"`
	Error  string `json:"erro,omitempty"`
}

func checkHTTPConfig(n FlowNode) error {
	target := strings.TrimSpace(n.Value)
	if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "{{") {
		return fmt.Errorf("escreva no nó %q um endereço que comece com https:// ou http://", n.ID)
	}
	if n.Operator != "" && !slices.Contains(httpMethods, n.Operator) {
		return fmt.Errorf("método inválido no nó %q", n.ID)
	}
	for _, line := range strings.Split(n.Headers, "\n") {
		if line = strings.TrimSpace(line); line != "" && strings.Index(line, ":") < 1 {
			return fmt.Errorf("no nó %q, escreva cada cabeçalho como Nome: valor", n.ID)
		}
	}
	if n.Field != "" && !connectionIDPattern.MatchString(n.Field) {
		return fmt.Errorf("escolha de novo a credencial do nó %q", n.ID)
	}
	return nil
}

// renderURL fills the address. A value goes in escaped, so it stays inside the
// path segment or query parameter it was written in; an address that is only a
// variable is taken as it is.
func (s flowScope) renderURL(tmpl string) (string, error) {
	tmpl = strings.TrimSpace(tmpl)
	if wholePlaceholder.MatchString(tmpl) {
		return s.render(tmpl)
	}
	var missing []string
	fill := func(part string, escape func(string) string) string {
		return placeholderPattern.ReplaceAllStringFunc(part, func(m string) string {
			path := placeholderPattern.FindStringSubmatch(m)[1]
			v, ok := s.lookup(path)
			if !ok {
				missing = append(missing, path)
			}
			return escape(stringify(v))
		})
	}
	path, query, hasQuery := strings.Cut(tmpl, "?")
	out := fill(path, url.PathEscape)
	if hasQuery {
		out += "?" + fill(query, url.QueryEscape)
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("campo não encontrado: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

func (s flowScope) httpRequest(n FlowNode) (httpCall, error) {
	call := httpCall{Method: n.Operator, Headers: http.Header{}}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	var err error
	if call.URL, err = s.renderURL(n.Value); err != nil {
		return call, err
	}
	// A body written as JSON is filled as JSON, so values cannot break it.
	switch body := strings.TrimSpace(n.Prompt); {
	case body == "":
	case json.Valid([]byte(body)):
		doc, err := s.renderJSON(body)
		if err != nil {
			return call, err
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return call, err
		}
		call.Body = string(raw)
	default:
		if call.Body, err = s.render(n.Prompt); err != nil {
			return call, err
		}
	}
	if json.Valid([]byte(call.Body)) {
		call.Headers.Set("Content-Type", "application/json")
	}
	for _, line := range strings.Split(n.Headers, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value, err = s.render(strings.TrimSpace(value))
		if err != nil {
			return call, err
		}
		call.Headers.Set(strings.TrimSpace(name), value)
	}
	return call, nil
}

// addCredential puts the stored secret on the request, only when it goes over
// HTTPS to the host the credential was saved for.
func addCredential(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, id string, call *httpCall) (failure string, err error) {
	credential, err := util.ParseUUID(id)
	if err != nil {
		return "credencial inválida", nil
	}
	var host, header string
	var sealed []byte
	err = tx.QueryRow(ctx, `SELECT host, header, value_enc FROM ext_flow_credential WHERE id = $1 AND workspace_id = $2`, credential, ws).Scan(&host, &header, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "a credencial não existe mais: escolha outra no nó", nil
	}
	if err != nil {
		return "", err
	}
	target, err := url.Parse(call.URL)
	if err != nil || target.Scheme != "https" || !strings.EqualFold(target.Hostname(), host) {
		return fmt.Sprintf("a credencial só pode ser enviada para https://%s", host), nil
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		return err.Error(), nil
	}
	if call.secret, err = box.Open(sealed); err != nil {
		return err.Error(), nil
	}
	call.Headers.Set(header, call.secret)
	return "", nil
}

// runHTTP is one look at an HTTP step: record the answer the sender left, give
// up on a request whose fate is unknown, or prepare the request to be sent
// once the run's transaction is committed.
func (e *FlowEngine) runHTTP(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode, step stepRecord, scope flowScope) (stepResult, error) {
	if len(step.Output) > 0 {
		var answer httpAnswer
		if err := json.Unmarshal(step.Output, &answer); err != nil {
			return stepResult{}, fmt.Errorf("decode http answer: %w", err)
		}
		if answer.Error != "" {
			return failed(answer.Error), nil
		}
		return finished(answer.Output), nil
	}
	if len(step.Input) > 0 {
		var sent struct {
			At time.Time `json:"enviado_em"`
		}
		if err := json.Unmarshal(step.Input, &sent); err != nil {
			return stepResult{}, fmt.Errorf("decode http request: %w", err)
		}
		if e.now().Sub(sent.At) > httpStaleAfter {
			// Never retried on its own: it may have reached the destination.
			return stepResult{failure: "não foi possível confirmar se a requisição foi feita: confira no destino antes de tentar de novo", final: true}, nil
		}
		return stepResult{}, nil // being sent
	}
	call, err := scope.httpRequest(node)
	if err != nil {
		return failed(err.Error()), nil
	}
	if node.Field != "" {
		failure, err := addCredential(ctx, tx, run.ws, node.Field, &call)
		if err != nil {
			return stepResult{}, err
		}
		if failure != "" {
			return failed(failure), nil
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1`, step.ID, map[string]any{
		"metodo": call.Method, "url": call.URL, "corpo": call.Body, "enviado_em": e.now().UTC(),
	}); err != nil {
		return stepResult{}, err
	}
	return stepResult{send: &call}, nil
}

// send performs the request and leaves the answer on the step, which the next
// tick picks up. A step cancelled in the meantime ignores it.
func (e *FlowEngine) send(ctx context.Context, nodeRunID pgtype.UUID, call httpCall) {
	dispatch := e.Go
	if dispatch == nil {
		dispatch = func(f func()) { f() }
	}
	ctx = context.WithoutCancel(ctx)
	dispatch(func() {
		answer := e.doHTTP(ctx, call)
		raw, err := json.Marshal(answer)
		if err == nil {
			_, err = e.Pool.Exec(ctx, `UPDATE ext_flow_node_run SET output = $2 WHERE id = $1 AND status = 'running' AND output IS NULL`, nodeRunID, raw)
		}
		if err != nil {
			// The step goes stale and fails with a message saying to check.
			logFlowError("flows: recording http answer failed", err)
		}
	})
}

func (e *FlowEngine) doHTTP(ctx context.Context, call httpCall) httpAnswer {
	redact := func(s string) string {
		if call.secret == "" {
			return s
		}
		return strings.ReplaceAll(s, call.secret, "***")
	}
	ctx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, call.Method, call.URL, strings.NewReader(call.Body))
	if err != nil {
		return httpAnswer{Error: "endereço inválido: " + redact(err.Error())}
	}
	req.Header = call.Headers
	client := guardedHTTPClient()
	if e.HTTPClient != nil {
		client = e.HTTPClient
	}
	// Redirects are followed only for a plain read: following one would repeat
	// an action, or carry a credential somewhere else.
	follow := *client
	follow.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if call.Method != http.MethodGet || call.secret != "" || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	res, err := follow.Do(req)
	if err != nil {
		if errors.Is(err, errInternalAddress) {
			return httpAnswer{Error: errInternalAddress.Error()}
		}
		return httpAnswer{Error: "a requisição falhou: " + redact(err.Error())}
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxHTTPBody+1))
	switch {
	case err != nil:
		return httpAnswer{Error: "a resposta foi interrompida: " + redact(err.Error())}
	case len(body) > maxHTTPBody:
		return httpAnswer{Error: "a resposta é grande demais (limite de 1 MB)"}
	case !utf8.Valid(body):
		return httpAnswer{Error: "a resposta não é texto"}
	}
	text := redact(strings.ReplaceAll(string(body), "\x00", ""))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		snippet := []rune(strings.TrimSpace(text))
		return httpAnswer{Error: fmt.Sprintf("o servidor respondeu %d: %s", res.StatusCode, string(snippet[:min(len(snippet), 300)]))}
	}
	var content any = text
	var parsed any
	if json.Unmarshal([]byte(text), &parsed) == nil {
		content = parsed
	}
	return httpAnswer{Output: map[string]any{"status": res.StatusCode, "corpo": content, "tipo": res.Header.Get("Content-Type")}}
}
