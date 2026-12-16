// Guardrail rules and the pure decision function (RF-09, RF-10). This file has
// no I/O: given merged rules and one tool call it answers allow, deny or ask.
package ext

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Rules are the limits of one layer (workspace policy or agent profile).
// Zero values mean "no restriction". For the two allow-lists, nil means "no
// restriction" and an empty list means "nothing is allowed".
type Rules struct {
	ReadOnly          bool     `json:"read_only"`
	DeniedTools       []string `json:"denied_tools"`
	ApprovalTools     []string `json:"approval_tools"`
	AllowedMCPServers []string `json:"allowed_mcp_servers"`
	AllowedModels     []string `json:"allowed_models"`
	MaxTurns          int      `json:"max_turns"`
	MaxCostUSD        float64  `json:"max_cost_usd"`
}

// IsZero reports whether the rules restrict nothing at all.
func (r Rules) IsZero() bool {
	return !r.ReadOnly && len(r.DeniedTools) == 0 && len(r.ApprovalTools) == 0 &&
		r.AllowedMCPServers == nil && r.AllowedModels == nil && r.MaxTurns == 0 && r.MaxCostUSD == 0
}

// Merge combines two layers; the most restrictive value of each field wins.
func Merge(a, b Rules) Rules {
	return Rules{
		ReadOnly:          a.ReadOnly || b.ReadOnly,
		DeniedTools:       union(a.DeniedTools, b.DeniedTools),
		ApprovalTools:     union(a.ApprovalTools, b.ApprovalTools),
		AllowedMCPServers: intersect(a.AllowedMCPServers, b.AllowedMCPServers),
		AllowedModels:     intersect(a.AllowedModels, b.AllowedModels),
		MaxTurns:          minSet(a.MaxTurns, b.MaxTurns),
		MaxCostUSD:        minSet(a.MaxCostUSD, b.MaxCostUSD),
	}
}

func union(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

func intersect(a, b []string) []string {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := []string{}
	for _, v := range a {
		if slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

func minSet[T int | float64](a, b T) T {
	if a == 0 || (b != 0 && b < a) {
		return b
	}
	return a
}

// Verdict is the outcome for one tool call.
type Verdict int

const (
	Allow Verdict = iota
	Deny
	Ask
)

// Tools a read-only agent may use. Anything not listed is denied, so a tool
// added by a future Claude Code release fails closed.
var readOnlyTools = map[string]bool{
	"Read": true, "Glob": true, "Grep": true, "LS": true, "NotebookRead": true,
	"TodoWrite": true, "ToolSearch": true, "Task": true, "Agent": true,
}

// deliveryCommand matches the Multica CLI calls an agent needs to read its
// issue and report back. The argument alphabet deliberately excludes quotes
// and every shell metacharacter, so nothing can be chained onto it.
var deliveryCommand = regexp.MustCompile(`^multica issue (get|status|comment (add|list))( [A-Za-z0-9_./:=@-]+)*$`)

func isDelivery(tool string, input map[string]any, cwd string) bool {
	switch tool {
	case "Bash":
		cmd, _ := input["command"].(string)
		return deliveryCommand.MatchString(strings.TrimSpace(cmd))
	case "Write":
		p, _ := input["file_path"].(string)
		return cwd != "" && p != "" && path.Clean(p) == path.Join(cwd, "reply.md")
	}
	return false
}

// matchRule reports whether a rule applies to a tool call. A rule is either a
// tool name with optional `*` wildcards, or `Bash(fragment)`, which matches
// any Bash command containing the fragment (whitespace-insensitive).
func matchRule(rule, tool string, input map[string]any) bool {
	if fragment, ok := strings.CutPrefix(rule, "Bash("); ok && strings.HasSuffix(fragment, ")") {
		if tool != "Bash" {
			return false
		}
		cmd, _ := input["command"].(string)
		want := strings.Join(strings.Fields(strings.TrimSuffix(fragment, ")")), " ")
		return want != "" && strings.Contains(strings.Join(strings.Fields(cmd), " "), want)
	}
	pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(rule), `\*`, ".*") + "$"
	ok, _ := regexp.MatchString(pattern, tool)
	return ok
}

// Decide evaluates one tool call. Deny rules always win; the calls an agent
// needs to deliver its result are exempt from read-only and from approval.
func Decide(r Rules, tool string, input map[string]any, cwd string) (Verdict, string) {
	for _, rule := range r.DeniedTools {
		if matchRule(rule, tool, input) {
			return Deny, "bloqueado pela regra \"" + rule + "\""
		}
	}
	if rest, ok := strings.CutPrefix(tool, "mcp__"); ok && r.AllowedMCPServers != nil {
		server, _, _ := strings.Cut(rest, "__")
		if !slices.Contains(r.AllowedMCPServers, server) {
			return Deny, "o servidor MCP \"" + server + "\" não está permitido para este agente"
		}
	}
	if isDelivery(tool, input, cwd) {
		return Allow, ""
	}
	if r.ReadOnly && !readOnlyTools[tool] {
		return Deny, "este agente é somente leitura e não pode usar " + tool
	}
	for _, rule := range r.ApprovalTools {
		if matchRule(rule, tool, input) {
			return Ask, "a regra \"" + rule + "\" exige aprovação humana"
		}
	}
	return Allow, ""
}
