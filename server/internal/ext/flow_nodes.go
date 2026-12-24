// The switch, set and wait nodes: their configuration and what they do. Pure
// logic except runWait, which records when the run may continue.
package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	handleDefault  = "default"
	handleError    = "error"
	maxRetries     = 3
	maxSwitchCases = 10
	maxWait        = 30 * 24 * time.Hour
)

var waitUnits = map[string]time.Duration{"minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour}

// switchCases are the values of a switch node, one per line. Each is also the
// name of the output that takes it.
func switchCases(n FlowNode) []string {
	var cases []string
	for _, line := range strings.Split(n.Value, "\n") {
		if c := strings.TrimSpace(line); c != "" {
			cases = append(cases, c)
		}
	}
	return cases
}

// branchHandles lists the outputs of a node that sends the run down only one of
// them, and nil for every other node.
func branchHandles(n FlowNode) []string {
	switch n.Type {
	case NodeCondition:
		return []string{"true", "false"}
	case NodeSwitch:
		return append(switchCases(n), handleDefault)
	}
	return nil
}

// canFail are the nodes whose work can fail for reasons outside the flow. They
// may be retried and may have an "error" output.
func canFail(n FlowNode) bool {
	switch n.Type {
	case NodeAgent, NodeCode, NodeHTTP, NodeSubflow:
		return true
	}
	return false
}

func retryLimit(n FlowNode) (int, error) {
	value := strings.TrimSpace(n.Retries)
	if value == "" || !canFail(n) {
		return 0, nil
	}
	retries, err := strconv.Atoi(value)
	if err != nil || retries < 0 || retries > maxRetries {
		return 0, fmt.Errorf("o nó %q pode ter de 0 a %d novas tentativas", n.ID, maxRetries)
	}
	return retries, nil
}

// catches reports whether a failure of the node is sent down its error output
// instead of failing the run.
func (g FlowGraph) catches(id string) bool {
	return slices.ContainsFunc(g.Edges, func(e FlowEdge) bool { return e.Source == id && e.Handle == handleError })
}

// checkNodeConfig validates the settings of the nodes that have their own, for
// publishing and for test runs alike.
func checkNodeConfig(n FlowNode) error {
	switch n.Type {
	case NodeLoop:
		return checkLoopConfig(n)
	case NodeSwitch:
		return checkSwitchConfig(n)
	case NodeSet:
		return checkSetConfig(n)
	case NodeWait:
		_, err := waitDuration(n)
		return err
	case NodeHTTP:
		return checkHTTPConfig(n)
	case NodeSubflow:
		return checkSubflowConfig(n)
	}
	return nil
}

func checkSwitchConfig(n FlowNode) error {
	if strings.TrimSpace(n.Field) == "" {
		return fmt.Errorf("escolha o campo que o nó %q vai comparar", n.ID)
	}
	cases := switchCases(n)
	switch {
	case len(cases) == 0:
		return fmt.Errorf("escreva ao menos um caso no nó %q", n.ID)
	case len(cases) > maxSwitchCases:
		return fmt.Errorf("o nó %q aceita até %d casos", n.ID, maxSwitchCases)
	case slices.Contains(cases, handleDefault):
		return fmt.Errorf("no nó %q, \"default\" é o nome da saída de quando nenhum caso bate: use outro texto", n.ID)
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c] {
			return fmt.Errorf("o caso %q está repetido no nó %q", c, n.ID)
		}
		seen[c] = true
	}
	return nil
}

func checkSetConfig(n FlowNode) error {
	if !json.Valid([]byte(n.Prompt)) {
		return fmt.Errorf("escreva um JSON válido no nó %q, com as variáveis entre aspas", n.ID)
	}
	return nil
}

func waitDuration(n FlowNode) (time.Duration, error) {
	amount, err := strconv.Atoi(strings.TrimSpace(n.Value))
	unit := waitUnits[n.Operator]
	if err != nil || amount < 1 || unit == 0 {
		return 0, fmt.Errorf("configure o tempo de espera do nó %q", n.ID)
	}
	if amount > int(maxWait/unit) {
		return 0, fmt.Errorf("a espera do nó %q pode ser de no máximo 30 dias", n.ID)
	}
	return time.Duration(amount) * unit, nil
}

var wholePlaceholder = regexp.MustCompile(`^\{\{\s*([^{}\s]+)\s*\}\}$`)

// renderJSON fills a JSON document. A string that is exactly one placeholder
// becomes the value itself, keeping its type; values never break the document,
// because they are inserted after it is parsed.
func (s flowScope) renderJSON(tmpl string) (any, error) {
	var doc any
	if err := json.Unmarshal([]byte(tmpl), &doc); err != nil {
		return nil, fmt.Errorf("JSON inválido: %w", err)
	}
	var walk func(v any) (any, error)
	walk = func(v any) (any, error) {
		switch x := v.(type) {
		case string:
			if m := wholePlaceholder.FindStringSubmatch(x); m != nil {
				value, ok := s.lookup(m[1])
				if !ok {
					return nil, fmt.Errorf("campo não encontrado: %s", m[1])
				}
				return value, nil
			}
			return s.render(x)
		case map[string]any:
			for key, child := range x {
				filled, err := walk(child)
				if err != nil {
					return nil, err
				}
				x[key] = filled
			}
		case []any:
			for i, child := range x {
				filled, err := walk(child)
				if err != nil {
					return nil, err
				}
				x[i] = filled
			}
		}
		return v, nil
	}
	return walk(doc)
}

func (s flowScope) switchCase(n FlowNode) (map[string]any, error) {
	v, ok := s.lookup(n.Field)
	if !ok {
		return nil, fmt.Errorf("campo não encontrado: %s", n.Field)
	}
	taken := handleDefault
	if got := strings.TrimSpace(stringify(v)); slices.Contains(switchCases(n), got) {
		taken = got
	}
	return map[string]any{"caso": taken, "valor": v}, nil
}

// runWait records the moment the run may continue the first time, and finishes
// the step once it has passed.
func (e *FlowEngine) runWait(ctx context.Context, tx pgx.Tx, node FlowNode, step stepRecord) (stepResult, error) {
	duration, err := waitDuration(node)
	if err != nil {
		return failed(err.Error()), nil
	}
	var input struct {
		Until time.Time `json:"ate"`
	}
	if len(step.Input) > 0 {
		if err := json.Unmarshal(step.Input, &input); err != nil {
			return stepResult{}, fmt.Errorf("decode wait: %w", err)
		}
	}
	if input.Until.IsZero() {
		input.Until = e.now().Add(duration).UTC().Truncate(time.Second)
		_, err := tx.Exec(ctx, `UPDATE ext_flow_node_run SET input = $2 WHERE id = $1`, step.ID, input)
		return stepResult{}, err
	}
	if e.now().Before(input.Until) {
		return stepResult{}, nil
	}
	return finished(input), nil
}

func (e *FlowEngine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}
