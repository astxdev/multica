// FORK: detection of a run stopped by the per-run cost ceiling (RF-12).

package agent

import "strings"

// claudeSubtypeMaxBudget is the result subtype Claude Code reports when
// --max-budget-usd is reached.
const claudeSubtypeMaxBudget = "error_max_budget_usd"

// claudeBudgetFailure returns a failure message that carries the subtype when
// the run was stopped by its cost ceiling, and "" otherwise. The server relies
// on the token to tell this apart from an ordinary failure.
func claudeBudgetFailure(subtype string) string {
	if strings.TrimSpace(subtype) != claudeSubtypeMaxBudget {
		return ""
	}
	return "claude stopped the run with " + claudeSubtypeMaxBudget + ": the cost ceiling for this run was reached"
}
