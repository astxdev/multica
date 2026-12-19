// Flow graph model: validation, data mapping and condition evaluation
// (RF-25, RF-26). Pure logic, no I/O.
package ext

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Node types of the MVP.
const (
	NodeTrigger   = "trigger"
	NodeAgent     = "agent"
	NodeCondition = "condition"
	NodeApproval  = "approval"
	NodeOutput    = "output"
	// NodeCommentChildren waits for every sub-issue of an earlier agent step to
	// finish, then comments on each one mentioning an agent. Config: Field is the
	// id of the agent node whose issue holds the sub-issues, AgentID the agent
	// to mention and Prompt the comment text.
	NodeCommentChildren = "comment_children"
	// NodePublishSocial queues one Facebook/Instagram post per sub-issue of an
	// earlier agent step. Config: Field is the id of the agent node whose issue
	// holds the sub-issues and Value the id of the social connection. The post
	// itself (caption, time, platforms) is read from the ```json block in each
	// sub-issue's description, and its images from the sub-issue's attachments.
	NodePublishSocial = "publish_social"
)

// FlowNode is one step of a flow. Which config fields apply depends on Type.
type FlowNode struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Position struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"position"`
	AgentID  string `json:"agent_id,omitempty"`
	Prompt   string `json:"prompt,omitempty"`
	Field    string `json:"field,omitempty"`
	Operator string `json:"operator,omitempty"`
	Value    string `json:"value,omitempty"`
}

// FlowEdge connects two nodes. Handle is "true" or "false" on edges leaving a
// condition and empty otherwise.
type FlowEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Handle string `json:"handle,omitempty"`
}

// FlowGraph is the persisted definition of a flow.
type FlowGraph struct {
	Nodes []FlowNode `json:"nodes"`
	Edges []FlowEdge `json:"edges"`
}

var nodeIDPattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

var conditionOperators = map[string]bool{
	"equals": true, "not_equals": true, "contains": true,
	"greater_than": true, "less_than": true, "exists": true,
}

func (g FlowGraph) node(id string) (FlowNode, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return FlowNode{}, false
}

// next returns the node reached from id through handle, or "" at a dead end.
func (g FlowGraph) next(id, handle string) string {
	for _, e := range g.Edges {
		if e.Source == id && e.Handle == handle {
			return e.Target
		}
	}
	return ""
}

func (g FlowGraph) trigger() string {
	for _, n := range g.Nodes {
		if n.Type == NodeTrigger {
			return n.ID
		}
	}
	return ""
}

// checkCommentChildren validates a comment_children node: it needs an agent to
// mention, a comment text and a source node that is an agent step (only agent
// steps own an issue that can hold sub-issues).
func (g FlowGraph) checkCommentChildren(n FlowNode) error {
	src, ok := g.node(strings.TrimSpace(n.Field))
	if !ok || src.Type != NodeAgent {
		return fmt.Errorf("escolha, no nó %q, o passo de agente que cria as sub-issues", n.ID)
	}
	if n.AgentID == "" {
		return fmt.Errorf("escolha o agente que será mencionado no nó %q", n.ID)
	}
	if strings.TrimSpace(n.Prompt) == "" {
		return fmt.Errorf("escreva o comentário do nó %q", n.ID)
	}
	return nil
}

var connectionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// checkPublishSocial validates a publish_social node: it needs a social
// connection and a source node that is an agent step (the one whose issue holds
// the post sub-issues).
func (g FlowGraph) checkPublishSocial(n FlowNode) error {
	src, ok := g.node(strings.TrimSpace(n.Field))
	if !ok || src.Type != NodeAgent {
		return fmt.Errorf("escolha, no nó %q, o passo de agente que cria os posts em sub-issues", n.ID)
	}
	if !connectionIDPattern.MatchString(strings.TrimSpace(n.Value)) {
		return fmt.Errorf("escolha a conexão do Facebook/Instagram no nó %q", n.ID)
	}
	return nil
}

// Validate reports why the graph cannot be published. Messages are shown to
// the user, so they are in pt-BR (RNF-08).
func (g FlowGraph) Validate() error {
	seen := map[string]bool{}
	triggers, outputs := 0, 0
	for _, n := range g.Nodes {
		if !nodeIDPattern.MatchString(n.ID) {
			return fmt.Errorf("o identificador %q só pode ter letras minúsculas, números, _ e -", n.ID)
		}
		if seen[n.ID] {
			return fmt.Errorf("há mais de um nó com o identificador %q", n.ID)
		}
		seen[n.ID] = true
		switch n.Type {
		case NodeTrigger:
			triggers++
		case NodeOutput:
			outputs++
		case NodeApproval:
		case NodeAgent:
			if n.AgentID == "" {
				return fmt.Errorf("escolha o agente do nó %q", n.ID)
			}
			if strings.TrimSpace(n.Prompt) == "" {
				return fmt.Errorf("escreva a instrução do nó %q", n.ID)
			}
		case NodeCondition:
			if strings.TrimSpace(n.Field) == "" || !conditionOperators[n.Operator] {
				return fmt.Errorf("configure o campo e o operador da condição %q", n.ID)
			}
		case NodeCommentChildren:
			if err := g.checkCommentChildren(n); err != nil {
				return err
			}
		case NodePublishSocial:
			if err := g.checkPublishSocial(n); err != nil {
				return err
			}
		default:
			return fmt.Errorf("tipo de nó desconhecido: %q", n.Type)
		}
	}
	if triggers != 1 {
		return errors.New("o fluxo precisa de exatamente um gatilho")
	}
	if outputs == 0 {
		return errors.New("o fluxo precisa de pelo menos um nó de saída")
	}
	out := map[string]map[string]bool{}
	for _, e := range g.Edges {
		src, ok := g.node(e.Source)
		if !ok || !seen[e.Target] {
			return errors.New("há uma conexão apontando para um nó que não existe")
		}
		if src.Type == NodeCondition {
			if e.Handle != "true" && e.Handle != "false" {
				return fmt.Errorf("as saídas da condição %q precisam ser verdadeiro ou falso", e.Source)
			}
		} else if e.Handle != "" {
			return fmt.Errorf("o nó %q não tem saídas nomeadas", e.Source)
		}
		if out[e.Source] == nil {
			out[e.Source] = map[string]bool{}
		}
		if out[e.Source][e.Handle] {
			return fmt.Errorf("o nó %q tem duas conexões na mesma saída; ramos paralelos ainda não são suportados", e.Source)
		}
		out[e.Source][e.Handle] = true
	}
	for _, n := range g.Nodes {
		want := 1
		switch n.Type {
		case NodeOutput:
			want = 0
		case NodeCondition:
			want = 2
		}
		if len(out[n.ID]) != want {
			switch want {
			case 0:
				return fmt.Errorf("o nó de saída %q não pode ter conexões saindo dele", n.ID)
			case 2:
				return fmt.Errorf("conecte as duas saídas da condição %q", n.ID)
			default:
				return fmt.Errorf("conecte o nó %q ao próximo passo", n.ID)
			}
		}
	}
	// Depth-first search for cycles; 1 = on the stack, 2 = done.
	state := map[string]int{}
	var visit func(id string) bool
	visit = func(id string) bool {
		if state[id] != 0 {
			return state[id] == 2
		}
		state[id] = 1
		for _, e := range g.Edges {
			if e.Source == id && !visit(e.Target) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	if !visit(g.trigger()) {
		return errors.New("o fluxo tem um ciclo")
	}
	for _, n := range g.Nodes {
		if state[n.ID] == 0 {
			return fmt.Errorf("o nó %q não é alcançado a partir do gatilho", n.ID)
		}
	}
	return nil
}

// flowScope is the data a node can reference: {"entrada": ..., "nos": {id: {"saida": ...}}}.
type flowScope map[string]any

func (s flowScope) lookup(path string) (any, bool) {
	var cur any = map[string]any(s)
	for _, key := range strings.Split(strings.TrimSpace(path), ".") {
		switch v := cur.(type) {
		case map[string]any:
			next, ok := v[key]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			cur = v[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

var placeholderPattern = regexp.MustCompile(`\{\{\s*([^{}\s]+)\s*\}\}`)

func stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

// render replaces every {{path}} with its value. A path that does not resolve
// is an error: running an agent with a silently empty input is worse.
func (s flowScope) render(tmpl string) (string, error) {
	var missing []string
	out := placeholderPattern.ReplaceAllStringFunc(tmpl, func(m string) string {
		path := placeholderPattern.FindStringSubmatch(m)[1]
		v, ok := s.lookup(path)
		if !ok {
			missing = append(missing, path)
		}
		return stringify(v)
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("campo não encontrado: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

func (s flowScope) evaluate(n FlowNode) (bool, error) {
	v, ok := s.lookup(n.Field)
	if n.Operator == "exists" {
		return ok, nil
	}
	if !ok {
		return false, fmt.Errorf("campo não encontrado: %s", n.Field)
	}
	got := stringify(v)
	switch n.Operator {
	case "equals":
		return got == n.Value, nil
	case "not_equals":
		return got != n.Value, nil
	case "contains":
		return strings.Contains(got, n.Value), nil
	case "greater_than", "less_than":
		a, err1 := strconv.ParseFloat(got, 64)
		b, err2 := strconv.ParseFloat(n.Value, 64)
		if err1 != nil || err2 != nil {
			return false, fmt.Errorf("a condição %q compara números, mas recebeu %q e %q", n.ID, got, n.Value)
		}
		if n.Operator == "greater_than" {
			return a > b, nil
		}
		return a < b, nil
	}
	return false, fmt.Errorf("operador desconhecido: %q", n.Operator)
}

// parseAgentOutput turns the final text of an agent into node output. A JSON
// object (optionally inside a ```json fence) is exposed field by field; any
// other text is exposed as {"texto": ...}.
func parseAgentOutput(text string) map[string]any {
	body := strings.TrimSpace(text)
	if strings.HasPrefix(body, "```") {
		if nl := strings.IndexByte(body, '\n'); nl >= 0 {
			body = strings.TrimSpace(strings.TrimSuffix(body[nl+1:], "```"))
		}
	}
	var obj map[string]any
	if json.Unmarshal([]byte(body), &obj) == nil && obj != nil {
		return obj
	}
	return map[string]any{"texto": text}
}
