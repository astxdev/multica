// Guardrail enforcement. At claim time the server adds launch arguments that
// make Claude Code ask /api/ext-guard/check before every tool call; the check
// endpoint evaluates the agent's rules and holds the call while a human
// decides. No daemon change is required.
package ext

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// approvalTTL is how long a tool call waits for a human before it is denied.
// It must stay below the hook's own polling budget, see hookScript.
const approvalTTL = 25 * time.Minute

// hookScript runs on the daemon host before every tool call. Claude Code
// blocks the call on exit code 2 or on a "deny" decision printed as JSON. A
// 403 carries that JSON, so the agent sees only the reason; every failure path
// (unreachable server, unexpected answer, timeout) exits with 2.
// 202 means "waiting for approval"; 560 polls of 3s outlast approvalTTL and
// finish before hookTimeoutSeconds, because a hook killed by its timeout
// would NOT block the call.
const hookScript = `i=$(cat); n=0
while [ $n -lt 560 ]; do
  r=$(printf '%s' "$i" | curl -sS -m 10 -w '\n%{http_code}' -X POST -H "Authorization: Bearer $MULTICA_TOKEN" -H 'Content-Type: application/json' --data-binary @- "${MULTICA_SERVER_URL%/}/api/ext-guard/check") || { echo 'guardrail: servidor inacessivel, acao negada' >&2; exit 2; }
  c=$(printf '%s\n' "$r" | tail -n 1)
  case "$c" in
    204) exit 0 ;;
    202) n=$((n+1)); sleep 3 ;;
    403) printf '%s\n' "$r" | sed '$d'; exit 0 ;;
    *) echo "guardrail: resposta inesperada ($c), acao negada" >&2; exit 2 ;;
  esac
done
echo 'guardrail: tempo de aprovacao esgotado, acao negada' >&2
exit 2`

const hookTimeoutSeconds = 2400

// Guardrails resolves and enforces guardrail rules.
type Guardrails struct {
	DB    db.DBTX
	Flags *featureflag.Service
}

// RulesFor returns the workspace policy merged with the agent's profile.
func (g *Guardrails) RulesFor(ctx context.Context, workspaceID, agentID pgtype.UUID) (Rules, error) {
	var policy, profile []byte
	err := g.DB.QueryRow(ctx, `
		SELECT (SELECT rules FROM ext_workspace_policy WHERE workspace_id = $1),
		       (SELECT p.rules FROM ext_agent_guardrail b
		          JOIN ext_guardrail_profile p ON p.id = b.profile_id AND p.workspace_id = b.workspace_id
		         WHERE b.agent_id = $2 AND b.workspace_id = $1)`,
		workspaceID, agentID).Scan(&policy, &profile)
	if err != nil {
		return Rules{}, fmt.Errorf("guardrails: load rules: %w", err)
	}
	var out Rules
	for _, raw := range [][]byte{policy, profile} {
		if raw == nil {
			continue
		}
		var layer Rules
		if err := json.Unmarshal(raw, &layer); err != nil {
			return Rules{}, fmt.Errorf("guardrails: decode rules: %w", err)
		}
		out = Merge(out, layer)
	}
	return out, nil
}

// LaunchArgs returns the custom_args a claimed task must run with. With no
// applicable rules it returns customArgs untouched. An error means the rules
// exist but cannot be enforced for this run: the caller must fail the task.
func (g *Guardrails) LaunchArgs(ctx context.Context, agent db.Agent, harness, model string, hasDisabledRuntimeSkills bool, customArgs []string) ([]string, error) {
	if g == nil || !enabled(ctx, g.Flags, FlagGuardrails) {
		return customArgs, nil
	}
	rules, err := g.RulesFor(ctx, agent.WorkspaceID, agent.ID)
	if err != nil {
		return nil, err
	}
	if rules.IsZero() {
		return customArgs, nil
	}
	if harness != "claude" {
		return nil, fmt.Errorf("guardrails: this agent has guardrails, which can only be enforced on the Claude Code runtime (runtime is %q)", harness)
	}
	if hasDisabledRuntimeSkills {
		// The daemon drops any --settings argument for these agents, which
		// would silently remove the hook.
		return nil, errors.New("guardrails: this agent has disabled runtime skills, which is incompatible with guardrails; re-enable the skills or remove the guardrail profile")
	}
	if rules.AllowedModels != nil && !slices.Contains(rules.AllowedModels, model) {
		return nil, fmt.Errorf("guardrails: model %q is not in the list of models allowed for this agent", model)
	}
	return buildLaunchArgs(rules, customArgs)
}

func buildLaunchArgs(rules Rules, customArgs []string) ([]string, error) {
	settings, err := json.Marshal(map[string]any{
		"hooks": map[string]any{"PreToolUse": []any{map[string]any{
			"matcher": "*",
			"hooks":   []any{map[string]any{"type": "command", "command": hookScript, "timeout": hookTimeoutSeconds}},
		}}},
	})
	if err != nil {
		return nil, fmt.Errorf("guardrails: encode settings: %w", err)
	}
	// User-supplied values for the flags we own must not compete with ours.
	owned := []string{"--settings"}
	if rules.MaxTurns > 0 {
		owned = append(owned, "--max-turns")
	}
	if rules.MaxCostUSD > 0 {
		owned = append(owned, "--max-budget-usd")
	}
	out := stripFlags(customArgs, owned)
	out = append(out, "--settings", string(settings))
	if rules.MaxTurns > 0 {
		out = append(out, "--max-turns", strconv.Itoa(rules.MaxTurns))
	}
	if rules.MaxCostUSD > 0 {
		out = append(out, "--max-budget-usd", strconv.FormatFloat(rules.MaxCostUSD, 'f', -1, 64))
	}
	return out, nil
}

func stripFlags(args, flags []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		name, _, inline := strings.Cut(args[i], "=")
		if !inline {
			name, _, inline = strings.Cut(args[i], " ")
		}
		if slices.Contains(flags, name) {
			if !inline && i+1 < len(args) {
				i++ // skip the flag's value
			}
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// Check is the endpoint polled by hookScript. It must sit behind the upstream
// auth middleware: the task, agent and workspace come from the headers that
// middleware derives from the task token.
//
// Responses: 204 allow, 202 waiting for a human, 403 deny (body = the hook's
// JSON decision).
func (g *Guardrails) Check(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Actor-Source") != "task_token" {
		http.Error(w, "task token required", http.StatusUnauthorized)
		return
	}
	ws, err1 := util.ParseUUID(r.Header.Get("X-Workspace-ID"))
	agentID, err2 := util.ParseUUID(r.Header.Get("X-Agent-ID"))
	taskID, err3 := util.ParseUUID(r.Header.Get("X-Task-ID"))
	if err := errors.Join(err1, err2, err3); err != nil {
		http.Error(w, "invalid task identity", http.StatusBadRequest)
		return
	}
	var in struct {
		Tool  string         `json:"tool_name"`
		Input map[string]any `json:"tool_input"`
		Cwd   string         `json:"cwd"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&in); err != nil || in.Tool == "" {
		http.Error(w, "invalid hook payload", http.StatusBadRequest)
		return
	}
	if !enabled(r.Context(), g.Flags, FlagGuardrails) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	rules, err := g.RulesFor(r.Context(), ws, agentID)
	if err != nil {
		http.Error(w, "failed to load rules", http.StatusInternalServerError)
		return
	}
	verdict, reason := Decide(rules, in.Tool, in.Input, in.Cwd)
	if verdict == Allow {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	raw, _ := json.Marshal(in.Input) // map keys are sorted, so this is stable
	sum := sha256.Sum256(append([]byte(in.Tool+"\x00"), raw...))
	fingerprint := hex.EncodeToString(sum[:])
	detail := strings.ToValidUTF8(string(raw[:min(len(raw), 4000)]), "")

	if verdict == Deny {
		if _, err := g.DB.Exec(r.Context(), `
			INSERT INTO ext_guardrail_event (workspace_id, agent_id, task_id, tool, detail, fingerprint, status, reason)
			VALUES ($1, $2, $3, $4, $5, $6, 'blocked', $7)`,
			ws, agentID, taskID, in.Tool, detail, fingerprint, reason); err != nil {
			http.Error(w, "failed to record block", http.StatusInternalServerError)
			return
		}
		denied(w, reason)
		return
	}

	status, err := g.approvalStatus(r.Context(), ws, agentID, taskID, in.Tool, detail, fingerprint, reason)
	if err != nil {
		http.Error(w, "failed to record approval", http.StatusInternalServerError)
		return
	}
	switch status {
	case "approved":
		w.WriteHeader(http.StatusNoContent)
	case "pending":
		w.WriteHeader(http.StatusAccepted)
	case "denied":
		denied(w, "uma pessoa negou esta ação")
	default:
		denied(w, "ninguém aprovou esta ação a tempo")
	}
}

func denied(w http.ResponseWriter, reason string) {
	respond(w, http.StatusForbidden, map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": "guardrail: " + reason,
	}})
}

// approvalStatus returns the state of the approval request for this exact
// call in this task, creating it on first sight and expiring it after
// approvalTTL.
func (g *Guardrails) approvalStatus(ctx context.Context, ws, agentID, taskID pgtype.UUID, tool, detail, fingerprint, reason string) (string, error) {
	if _, err := g.DB.Exec(ctx, `
		INSERT INTO ext_guardrail_event (workspace_id, agent_id, task_id, tool, detail, fingerprint, status, reason)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7)
		ON CONFLICT (task_id, fingerprint) WHERE status <> 'blocked' DO NOTHING`,
		ws, agentID, taskID, tool, detail, fingerprint, reason); err != nil {
		return "", err
	}
	if _, err := g.DB.Exec(ctx, `
		UPDATE ext_guardrail_event SET status = 'expired', decided_at = now()
		WHERE task_id = $1 AND fingerprint = $2 AND status = 'pending'
		  AND created_at < now() - make_interval(secs => $3)`,
		taskID, fingerprint, approvalTTL.Seconds()); err != nil {
		return "", err
	}
	var status string
	err := g.DB.QueryRow(ctx, `
		SELECT status FROM ext_guardrail_event
		WHERE task_id = $1 AND fingerprint = $2 AND status <> 'blocked'`, taskID, fingerprint).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "expired", nil
	}
	return status, err
}
