package agent

import (
	"strings"
	"testing"
)

func TestClaudeBudgetFailure(t *testing.T) {
	if got := claudeBudgetFailure("error_max_budget_usd"); !strings.Contains(got, claudeSubtypeMaxBudget) {
		t.Fatalf("budget stop must carry the subtype, got %q", got)
	}
	for _, subtype := range []string{"", "success", "error_max_turns"} {
		if got := claudeBudgetFailure(subtype); got != "" {
			t.Fatalf("%q must not be reported as a budget stop, got %q", subtype, got)
		}
	}
}
