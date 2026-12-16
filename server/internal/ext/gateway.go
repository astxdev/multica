// Model gateway (RF-02, RF-03, RF-04): when an agent is bound to a catalog
// model, each task claim is rewritten so the agent CLI talks to LiteLLM using
// a short-lived virtual key restricted to that model. Provider credentials
// stay inside LiteLLM and the master key stays on the server.
package ext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// GatewayConfig is the LiteLLM connection, read from the server environment.
type GatewayConfig struct {
	// AdminURL is how the server reaches LiteLLM to mint keys.
	AdminURL string
	// AgentURL is how agent processes on the daemon host reach LiteLLM.
	AgentURL  string
	MasterKey string
	// TaskBudgetUSD caps what a single task's virtual key can spend.
	TaskBudgetUSD float64
}

// GatewayConfigFromEnv reads the MULTICA_EXT_LITELLM_* variables.
func GatewayConfigFromEnv() GatewayConfig {
	cfg := GatewayConfig{
		AdminURL:      strings.TrimRight(os.Getenv("MULTICA_EXT_LITELLM_URL"), "/"),
		AgentURL:      strings.TrimRight(os.Getenv("MULTICA_EXT_LITELLM_AGENT_URL"), "/"),
		MasterKey:     os.Getenv("MULTICA_EXT_LITELLM_MASTER_KEY"),
		TaskBudgetUSD: 5,
	}
	if v, err := strconv.ParseFloat(os.Getenv("MULTICA_EXT_LITELLM_TASK_BUDGET_USD"), 64); err == nil && v > 0 {
		cfg.TaskBudgetUSD = v
	}
	return cfg
}

// Override is what a claim must change for a gateway-bound agent.
type Override struct {
	Model string
	Env   map[string]string
}

// Gateway resolves claim overrides for agents bound to a catalog model.
type Gateway struct {
	Flags  *featureflag.Service
	Config GatewayConfig
	Client *http.Client
}

// NewGateway builds a Gateway with a bounded HTTP client.
func NewGateway(flags *featureflag.Service, cfg GatewayConfig) *Gateway {
	return &Gateway{Flags: flags, Config: cfg, Client: &http.Client{Timeout: 10 * time.Second}}
}

// compatible reports whether a catalog model can drive the given harness.
// Only Claude Code is wired today; other harnesses get no models until their
// injection is implemented (fail closed).
func compatible(harness string, toolCalling, anthropicFormat bool) bool {
	return harness == "claude" && toolCalling && anthropicFormat
}

// Resolve returns the override for a claimed task, or nil when the agent runs
// as upstream would. An error means the agent IS bound to a gateway model but
// cannot use it: the caller must fail the task, never fall back silently to
// the host's own Claude credentials.
func (g *Gateway) Resolve(ctx context.Context, q *db.Queries, agent db.Agent, harness string, taskID pgtype.UUID) (*Override, error) {
	if g == nil || !enabled(ctx, g.Flags, FlagModelGateway) {
		return nil, nil
	}
	var (
		gatewayID                    string
		toolCalling, anthropicFormat bool
	)
	err := q.ExtDB().QueryRow(ctx, `
		SELECT m.gateway_id, m.tool_calling, m.anthropic_format
		FROM ext_agent_model b
		JOIN ext_model m ON m.id = b.model_id AND m.workspace_id = b.workspace_id
		WHERE b.agent_id = $1 AND b.workspace_id = $2`,
		agent.ID, agent.WorkspaceID,
	).Scan(&gatewayID, &toolCalling, &anthropicFormat)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("model gateway: load agent binding: %w", err)
	}
	if !compatible(harness, toolCalling, anthropicFormat) {
		return nil, fmt.Errorf("model gateway: model %q is not compatible with harness %q", gatewayID, harness)
	}
	if g.Config.AdminURL == "" || g.Config.AgentURL == "" || g.Config.MasterKey == "" {
		return nil, errors.New("model gateway: agent uses a gateway model but MULTICA_EXT_LITELLM_* is not configured on the server")
	}
	key, err := g.mintKey(ctx, gatewayID, taskID)
	if err != nil {
		return nil, err
	}
	return &Override{
		Model: gatewayID,
		Env: map[string]string{
			"ANTHROPIC_BASE_URL":   g.Config.AgentURL,
			"ANTHROPIC_AUTH_TOKEN": key,
			// Blank out credentials the daemon process might otherwise leak
			// into the child; they would compete with the virtual key.
			"ANTHROPIC_API_KEY":       "",
			"CLAUDE_CODE_OAUTH_TOKEN": "",
			// Claude Code uses secondary models for background work and
			// subagents. The key only allows one model, so pin them all.
			"ANTHROPIC_MODEL":                gatewayID,
			"ANTHROPIC_SMALL_FAST_MODEL":     gatewayID,
			"ANTHROPIC_DEFAULT_HAIKU_MODEL":  gatewayID,
			"ANTHROPIC_DEFAULT_SONNET_MODEL": gatewayID,
			"ANTHROPIC_DEFAULT_OPUS_MODEL":   gatewayID,
			"CLAUDE_CODE_SUBAGENT_MODEL":     gatewayID,
		},
	}, nil
}

// mintKey asks LiteLLM for a 24h key (the upstream task token lifetime) that
// can only call one model and only spend the per-task budget.
func (g *Gateway) mintKey(ctx context.Context, gatewayID string, taskID pgtype.UUID) (string, error) {
	body, err := json.Marshal(map[string]any{
		"models":     []string{gatewayID},
		"duration":   "24h",
		"max_budget": g.Config.TaskBudgetUSD,
		"metadata":   map[string]string{"multica_task_id": taskID.String()},
	})
	if err != nil {
		return "", fmt.Errorf("model gateway: encode key request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Config.AdminURL+"/key/generate", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("model gateway: build key request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+g.Config.MasterKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := g.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("model gateway: LiteLLM unreachable: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// The response body is deliberately not included: this error is shown
		// in the task and may echo request data.
		return "", fmt.Errorf("model gateway: LiteLLM refused to mint a key (HTTP %d)", res.StatusCode)
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Key == "" {
		return "", errors.New("model gateway: LiteLLM returned no key")
	}
	return out.Key, nil
}
