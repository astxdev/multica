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
	for _, table := range []string{"ext_agent_model", "ext_model", "ext_runtime_limit"} {
		if _, err := qtx.ExtDB().Exec(ctx, "DELETE FROM "+table+" WHERE workspace_id = $1", workspaceID); err != nil {
			return fmt.Errorf("delete %s: %w", table, err)
		}
	}
	return nil
}
