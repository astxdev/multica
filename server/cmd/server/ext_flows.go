// FORK: wiring between the flow executor (internal/ext) and the upstream
// issue service. It lives here because internal/ext cannot import
// internal/service (service already imports ext).
package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/ext"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// startFlowEngine starts the flow executor for the lifetime of the process.
// It does nothing while the ext_flows flag is off.
func startFlowEngine(pool *pgxpool.Pool, flags *featureflag.Service, issues *service.IssueService, tasks *service.TaskService) {
	if pool == nil || flags == nil || issues == nil || tasks == nil || !flags.IsEnabled(context.Background(), ext.FlagFlows, false) {
		return
	}
	engine := &ext.FlowEngine{
		Pool:    pool,
		NextRun: service.ComputeNextRun,
		CancelTask: func(ctx context.Context, taskID pgtype.UUID) error {
			_, err := tasks.CancelTask(ctx, taskID)
			return err
		},
		CreateIssue: func(ctx context.Context, in ext.AgentIssue) (pgtype.UUID, error) {
			res, err := issues.Create(ctx, service.IssueCreateParams{
				WorkspaceID:    in.WorkspaceID,
				Title:          in.Title,
				Description:    pgtype.Text{String: in.Description, Valid: true},
				Status:         "todo",
				Priority:       "none",
				AssigneeType:   pgtype.Text{String: "agent", Valid: true},
				AssigneeID:     in.AgentID,
				CreatorType:    "member",
				CreatorID:      in.CreatorID,
				AllowDuplicate: true,
			}, service.IssueCreateOpts{Platform: "flow"})
			if err != nil {
				return pgtype.UUID{}, err
			}
			if !res.AssignedTaskID.Valid {
				return res.Issue.ID, errors.New("o agente não aceitou a tarefa: confira se ele tem um runtime ativo")
			}
			return res.Issue.ID, nil
		},
	}
	go engine.Run(context.Background())
}
