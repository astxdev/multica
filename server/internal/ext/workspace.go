// Workspace lifecycle support for fork-owned tables.
package ext

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// DeleteWorkspaceData removes every fork-owned row of a workspace. It runs in
// the upstream workspace-deletion transaction.
func DeleteWorkspaceData(ctx context.Context, qtx *db.Queries, workspaceID pgtype.UUID) error {
	for _, table := range []string{"daily_task", "ext_agent_model", "ext_model", "ext_runtime_limit",
		"ext_agent_guardrail", "ext_guardrail_profile", "ext_workspace_policy", "ext_guardrail_event",
		"ext_skill_version", "ext_agent_skill_pin", "ext_agent_version", "ext_task_agent_version", "ext_agent_profile",
		"ext_flow", "ext_flow_version", "ext_service", "ext_flow_run", "ext_flow_node_run",
		"ext_social_connection", "ext_social_post", "ext_social_account", "ext_client_approval",
		"ext_figma_account", "ext_figma_export", "ext_subscription",
		"ext_flow_credential", "ext_flow_task_issue", "ext_flow_failure",
		"ext_client", "ext_client_media_folder", "ext_client_file", "ext_catalog_item"} {
		if _, err := qtx.ExtDB().Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", workspaceID); err != nil {
			return fmt.Errorf("delete %s: %w", table, err)
		}
	}
	return nil
}
