// Flow graph model: validation, data mapping and condition evaluation
// (RF-25, RF-26). Pure logic, no I/O.
package ext

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	// NodeJoin waits for every branch that reaches it and exposes their outputs
	// by node id (RF-31).
	NodeJoin = "join"
	// NodeLoop repeats the nodes after its "item" handle once per element of a
	// list, then continues through "done". Config: Field is the path of the
	// list, Operator "parallel" runs the items together (otherwise one at a
	// time) and Value is the maximum number of items.
	NodeLoop = "loop"
	// NodeCode runs the JavaScript in Prompt, which receives entrada, nos and,
	// inside a loop, item and indice; what it returns is the output.
	NodeCode = "code"
	// NodeSwitch sends the run down the output named after the value of Field,
	// or "default". Value holds the cases, one per line.
	NodeSwitch = "switch"
	// NodeSet builds data from the JSON in Prompt, whose strings may hold
	// placeholders.
	NodeSet = "set"
	// NodeWait holds its branch for Value units of time; Operator is "minutes",
	// "hours" or "days".
	NodeWait = "wait"
	// NodeHTTP calls an address: Operator is the method, Value the URL, Headers
	// one "Name: value" per line, Prompt the body and Field the credential id.
	NodeHTTP = "http"
	// NodeSubflow runs the published flow whose id is Field, with the JSON in
	// Prompt (or this run's input) as its input.
	NodeSubflow = "subflow"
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
	// NodeSendApproval sends the client one approval link for the posts of an
	// earlier agent step. Config: Field is the id of that agent node and Value
	// the minutes to wait for other posts of the same project (default 30).
	NodeSendApproval = "send_approval"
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
	Headers  string `json:"headers,omitempty"`
	// Retries is how many more times a failing node is tried.
	Retries string `json:"retries,omitempty"`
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
		case NodeApproval, NodeJoin:
		case NodeCode:
			if strings.TrimSpace(n.Prompt) == "" {
				return fmt.Errorf("escreva o código do nó %q", n.ID)
			}
		case NodeLoop, NodeSwitch, NodeSet, NodeWait, NodeHTTP, NodeSubflow:
			if err := checkNodeConfig(n); err != nil {
				return err
			}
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
		case NodeSendApproval:
			if err := g.checkSendApproval(n); err != nil {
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
	for _, n := range g.Nodes {
		if _, err := retryLimit(n); err != nil {
			return err
		}
	}
	if triggers != 1 {
		return errors.New("o fluxo precisa de exatamente um gatilho")
	}
	if outputs == 0 {
		return errors.New("o fluxo precisa de pelo menos um nó de saída")
	}
	if err := g.checkEdges(seen); err != nil {
		return err
	}
	out := map[string]map[string]bool{}
	for _, e := range g.Edges {
		src, _ := g.node(e.Source)
		if e.Handle == handleError {
			// Kept apart: it does not count as the node's way forward.
			if !canFail(src) {
				return fmt.Errorf("o nó %q não tem saída de erro", e.Source)
			}
			continue
		}
		if src.Type == NodeCondition {
			if e.Handle != "true" && e.Handle != "false" {
				return fmt.Errorf("as saídas da condição %q precisam ser verdadeiro ou falso", e.Source)
			}
		} else if src.Type == NodeLoop {
			if e.Handle != handleItem && e.Handle != handleDone {
				return fmt.Errorf("as saídas do loop %q precisam ser item ou depois", e.Source)
			}
		} else if src.Type == NodeSwitch {
			if !slices.Contains(branchHandles(src), e.Handle) {
				return fmt.Errorf("o nó %q tem uma conexão em uma saída que não existe mais", e.Source)
			}
		} else if e.Handle != "" {
			return fmt.Errorf("o nó %q não tem saídas nomeadas", e.Source)
		}
		if out[e.Source] == nil {
			out[e.Source] = map[string]bool{}
		}
		out[e.Source][e.Handle] = true
	}
	inBody := g.bodies()
	for _, n := range g.Nodes {
		// Inside a loop a node with no connection ends the item.
		end := inBody[n.ID] != "" && len(out[n.ID]) == 0
		switch {
		case n.Type == NodeLoop:
			if !out[n.ID][handleItem] || !out[n.ID][handleDone] {
				return fmt.Errorf("conecte as saídas item e depois do nó %q", n.ID)
			}
		case n.Type == NodeOutput:
			if len(out[n.ID]) != 0 {
				return fmt.Errorf("o nó de saída %q não pode ter conexões saindo dele", n.ID)
			}
		case n.Type == NodeSwitch:
			if len(out[n.ID]) != len(branchHandles(n)) && (inBody[n.ID] == "" || end) {
				return fmt.Errorf("conecte todas as saídas do nó %q, incluindo a default", n.ID)
			}
		case n.Type == NodeCondition:
			if len(out[n.ID]) != 2 && (inBody[n.ID] == "" || end) {
				return fmt.Errorf("conecte as duas saídas da condição %q", n.ID)
			}
		case len(out[n.ID]) == 0 && !end:
			return fmt.Errorf("conecte o nó %q ao próximo passo", n.ID)
		}
	}
	if err := g.checkCycle(); err != nil {
		return err
	}
	if err := g.checkLoops(); err != nil {
		return err
	}
	reachable := g.reachable()
	for _, n := range g.Nodes {
		if !reachable[n.ID] {
			return fmt.Errorf("o nó %q não é alcançado a partir do gatilho", n.ID)
		}
	}
	return g.checkReferences()
}

// checkEdges rejects edges to missing nodes and the same connection twice.
func (g FlowGraph) checkEdges(nodes map[string]bool) error {
	seen := map[FlowEdge]bool{}
	for _, e := range g.Edges {
		if !nodes[e.Source] || !nodes[e.Target] {
			return errors.New("há uma conexão apontando para um nó que não existe")
		}
		if seen[e] {
			return fmt.Errorf("há uma conexão repetida entre %q e %q", e.Source, e.Target)
		}
		seen[e] = true
	}
	return nil
}

// checkCycle rejects a cycle reachable from the trigger.
func (g FlowGraph) checkCycle() error {
	// Depth-first; 1 = on the stack, 2 = done.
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
	return nil
}

// checkReferences requires every node a step reads from to come before it: with
// parallel branches, a sibling may not have run yet.
func (g FlowGraph) checkReferences() error {
	inBody := g.bodies()
	for _, n := range g.Nodes {
		var paths []string
		if n.Type != NodeCode {
			text := n.Prompt
			if n.Type == NodeHTTP {
				text += "\n" + n.Value + "\n" + n.Headers
			}
			for _, m := range placeholderPattern.FindAllStringSubmatch(text, -1) {
				paths = append(paths, m[1])
			}
		}
		if n.Type == NodeCondition && n.Operator != "exists" {
			paths = append(paths, strings.TrimSpace(n.Field))
		}
		if n.Type == NodeCommentChildren || n.Type == NodePublishSocial || n.Type == NodeSendApproval {
			source := strings.TrimSpace(n.Field)
			// These read the step's issue, which lives in the run of the item.
			if loop := inBody[n.ID]; loop != "" && inBody[source] != loop {
				return fmt.Errorf("o nó %q está dentro de um loop: o passo que ele lê precisa estar no mesmo loop", n.ID)
			}
			paths = append(paths, "nos."+source)
		}
		if n.Type == NodeLoop || n.Type == NodeSwitch {
			paths = append(paths, strings.TrimSpace(n.Field))
		}
		before := g.ancestors(n.ID)
		for _, path := range paths {
			parts := strings.Split(path, ".")
			if parts[0] != "nos" || len(parts) < 2 {
				continue
			}
			if _, ok := g.node(parts[1]); !ok {
				return fmt.Errorf("o nó %q usa %q, que não existe", n.ID, parts[1])
			}
			if parts[1] == inBody[n.ID] {
				return fmt.Errorf("o nó %q está dentro do loop: use {{item}} no lugar da saída de %q", n.ID, parts[1])
			}
			if !before[parts[1]] {
				return fmt.Errorf("o nó %q usa %q, que não vem antes dele no fluxo", n.ID, parts[1])
			}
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
