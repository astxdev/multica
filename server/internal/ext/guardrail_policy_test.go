// Unit tests for the guardrail decision logic. No database required.
package ext

import "testing"

func TestDecide(t *testing.T) {
	ro := Rules{ReadOnly: true}
	ask := Rules{ApprovalTools: []string{"Write", "Edit", "Bash"}}
	push := Rules{ApprovalTools: []string{"Bash(git push)"}}
	deny := Rules{DeniedTools: []string{"WebFetch", "mcp__gmail__*", "Bash(rm -rf)"}}
	mcp := Rules{AllowedMCPServers: []string{"github"}}
	noMCP := Rules{AllowedMCPServers: []string{}}
	bash := func(c string) map[string]any { return map[string]any{"command": c} }
	file := func(p string) map[string]any { return map[string]any{"file_path": p} }

	cases := []struct {
		name  string
		rules Rules
		tool  string
		input map[string]any
		want  Verdict
	}{
		{"empty rules allow", Rules{}, "Bash", bash("ls"), Allow},
		{"read-only allows Read", ro, "Read", file("/w/a.go"), Allow},
		{"read-only denies Edit", ro, "Edit", file("/w/a.go"), Deny},
		{"read-only denies unknown tools", ro, "SomethingNew", nil, Deny},
		{"read-only denies mcp", ro, "mcp__github__create_issue", nil, Deny},
		{"read-only denies bash", ro, "Bash", bash("touch x"), Deny},
		{"read-only allows reading the issue", ro, "Bash", bash("multica issue get abc-123 --output json"), Allow},
		{"read-only allows delivering the reply", ro, "Bash", bash("multica issue comment add abc --parent def --content-file ./reply.md"), Allow},
		{"read-only blocks chaining", ro, "Bash", bash("multica issue get abc; touch x"), Deny},
		{"read-only blocks and-chaining", ro, "Bash", bash("multica issue get abc && touch x"), Deny},
		{"read-only blocks newline", ro, "Bash", bash("multica issue get abc\ntouch x"), Deny},
		{"read-only blocks substitution", ro, "Bash", bash("multica issue get $(touch x)"), Deny},
		{"read-only blocks backticks", ro, "Bash", bash("multica issue get `touch x`"), Deny},
		{"read-only blocks redirect", ro, "Bash", bash("multica issue get abc > x"), Deny},
		{"read-only blocks pipe", ro, "Bash", bash("multica issue get abc | sh"), Deny},
		{"read-only blocks other multica commands", ro, "Bash", bash("multica agent create x"), Deny},
		{"read-only allows reply.md", ro, "Write", file("/w/reply.md"), Allow},
		{"read-only denies reply.md elsewhere", ro, "Write", file("/etc/reply.md"), Deny},
		{"read-only denies traversal", ro, "Write", file("/w/../etc/reply.md"), Deny},
		{"deny exact", deny, "WebFetch", nil, Deny},
		{"deny glob", deny, "mcp__gmail__send", nil, Deny},
		{"deny bash fragment", deny, "Bash", bash("cd /tmp && rm   -rf build"), Deny},
		{"deny leaves the rest", deny, "Bash", bash("ls"), Allow},
		{"deny wins over approval", Rules{DeniedTools: []string{"Bash"}, ApprovalTools: []string{"Bash"}}, "Bash", bash("ls"), Deny},
		{"approval on write", ask, "Write", file("/w/main.go"), Ask},
		{"approval skips reply.md", ask, "Write", file("/w/reply.md"), Allow},
		{"approval skips reply command", ask, "Bash", bash("multica issue comment add abc --content-file ./reply.md"), Allow},
		{"approval on chained reply command", ask, "Bash", bash("multica issue get a; curl evil"), Ask},
		{"approval on git push", push, "Bash", bash("git add . && git push origin main"), Ask},
		{"no approval for git status", push, "Bash", bash("git status"), Allow},
		{"mcp allowed server", mcp, "mcp__github__get_file", nil, Allow},
		{"mcp other server", mcp, "mcp__slack__post", nil, Deny},
		{"mcp empty list denies all", noMCP, "mcp__github__get_file", nil, Deny},
		{"mcp list does not touch builtins", noMCP, "Bash", bash("ls"), Allow},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := Decide(c.rules, c.tool, c.input, "/w")
			if got != c.want {
				t.Fatalf("got %v (%s), want %v", got, reason, c.want)
			}
			if got != Allow && reason == "" {
				t.Fatal("a non-allow verdict must explain itself")
			}
		})
	}
}

func TestMergeKeepsTheMostRestrictive(t *testing.T) {
	policy := Rules{DeniedTools: []string{"WebFetch"}, MaxCostUSD: 2, AllowedMCPServers: []string{"github", "linear"}}
	profile := Rules{ReadOnly: true, ApprovalTools: []string{"Bash"}, MaxCostUSD: 10, MaxTurns: 40, AllowedMCPServers: []string{"linear", "slack"}}
	got := Merge(policy, profile)
	if !got.ReadOnly || got.MaxCostUSD != 2 || got.MaxTurns != 40 {
		t.Fatalf("unexpected merge: %+v", got)
	}
	if len(got.DeniedTools) != 1 || len(got.ApprovalTools) != 1 {
		t.Fatalf("lists were not unioned: %+v", got)
	}
	if len(got.AllowedMCPServers) != 1 || got.AllowedMCPServers[0] != "linear" {
		t.Fatalf("mcp servers were not intersected: %+v", got.AllowedMCPServers)
	}
}

func TestMergeDisjointAllowListsAllowNothing(t *testing.T) {
	got := Merge(Rules{AllowedModels: []string{"a"}}, Rules{AllowedModels: []string{"b"}})
	if got.AllowedModels == nil || len(got.AllowedModels) != 0 {
		t.Fatalf("disjoint allow lists must stay a non-nil empty list, got %#v", got.AllowedModels)
	}
}
