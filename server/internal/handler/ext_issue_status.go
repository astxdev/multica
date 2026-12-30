// Status changes the fork makes on its own: the client's answer to a post and
// its publication. They go through here so they behave like a change made by a
// person: parent notification, activity and realtime update.
package handler

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// ApplyClientDecision moves a post issue to done when the client approves it,
// to cancelled when they reject it, or to blocked when they ask for changes.
func (h *Handler) ApplyClientDecision(ctx context.Context, workspace, issue pgtype.UUID, answer ext.ClientAnswer) error {
	status := "blocked"
	switch answer {
	case ext.AnswerApproved:
		status = "done"
	case ext.AnswerRejected:
		status = "cancelled"
	}
	return h.setExtIssueStatus(ctx, workspace, issue, status, "client_approval")
}

// SendIssueToClientReview puts a post in the status that waits for the client.
func (h *Handler) SendIssueToClientReview(ctx context.Context, workspace, issue pgtype.UUID) error {
	return h.setExtIssueStatus(ctx, workspace, issue, "in_review", "flow")
}

// MarkIssuePublished records that the issue's posts are live.
func (h *Handler) MarkIssuePublished(ctx context.Context, workspace, issue pgtype.UUID) error {
	return h.setExtIssueStatus(ctx, workspace, issue, "published", "social_publisher")
}

// setExtIssueStatus never reopens a cancelled or an already published issue.
func (h *Handler) setExtIssueStatus(ctx context.Context, workspace, id pgtype.UUID, status, source string) error {
	issue, err := h.Queries.GetIssue(ctx, id)
	if err != nil {
		return fmt.Errorf("load issue: %w", err)
	}
	if issue.WorkspaceID != workspace || issue.Status == status || issue.Status == "cancelled" || issue.Status == "published" {
		return nil
	}
	updated, err := h.Queries.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{ID: id, Status: status, WorkspaceID: workspace})
	if err != nil {
		return fmt.Errorf("set issue status %s: %w", status, err)
	}
	h.notifyParentOfChildDone(ctx, issue, updated)
	workspaceID := uuidToString(workspace)
	h.publish(protocol.EventIssueUpdated, workspaceID, "system", "", map[string]any{
		"issue":          issueToResponse(updated, h.getIssuePrefix(ctx, workspace)),
		"status_changed": true,
		"prev_status":    issue.Status,
		"creator_type":   issue.CreatorType,
		"creator_id":     uuidToString(issue.CreatorID),
		"source":         source,
	})
	return nil
}
