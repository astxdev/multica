// FORK: delivers art exported from Figma on a post issue. The export lives in
// internal/ext, which has no file storage or realtime access.
package handler

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// figmaDeliveryNote is the text of the delivery comment.
const figmaDeliveryNote = "🎨 Arte atualizada a partir do Figma."

// DeliverArt posts the exported slides, in order, as a comment of author on the
// issue. It wakes no agent. The images only become the post's art with the last
// write, RecordArtExport, so a failure halfway leaves the previous art in place.
func (h *Handler) DeliverArt(ctx context.Context, workspace, issueID, author pgtype.UUID, files []ext.ArtFile) error {
	if h.Storage == nil {
		return fmt.Errorf("file storage is not configured")
	}
	issue, err := h.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: issueID, WorkspaceID: workspace})
	if err != nil {
		return fmt.Errorf("load issue: %w", err)
	}
	// Upload first: a storage failure then leaves no comment behind.
	params := make([]db.CreateAttachmentParams, len(files))
	for i, file := range files {
		// Version 7 ids grow with time, which keeps the slide order.
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		link, err := h.Storage.Upload(ctx, "workspaces/"+uuidToString(workspace)+"/"+id.String()+".png", file.Data, "image/png", file.Name)
		if err != nil {
			return fmt.Errorf("upload %s: %w", file.Name, err)
		}
		params[i] = db.CreateAttachmentParams{
			ID:           pgtype.UUID{Bytes: id, Valid: true},
			WorkspaceID:  workspace,
			IssueID:      issueID,
			UploaderType: "member",
			UploaderID:   author,
			Filename:     file.Name,
			Url:          link,
			ContentType:  "image/png",
			SizeBytes:    int64(len(file.Data)),
		}
	}
	comment, err := h.Queries.CreateComment(ctx, db.CreateCommentParams{
		IssueID:     issueID,
		WorkspaceID: workspace,
		AuthorType:  "member",
		AuthorID:    author,
		Content:     figmaDeliveryNote,
		Type:        "comment",
	})
	if err != nil {
		return fmt.Errorf("create comment: %w", err)
	}
	attachments := make([]AttachmentResponse, len(params))
	for i, p := range params {
		p.CommentID = comment.ID
		att, err := h.Queries.CreateAttachment(ctx, p)
		if err != nil {
			return fmt.Errorf("create attachment: %w", err)
		}
		attachments[i] = h.attachmentToResponse(att, attachmentURLModeSigned)
	}
	if err := ext.RecordArtExport(ctx, h.DB, workspace, issueID, comment.ID); err != nil {
		return fmt.Errorf("record export: %w", err)
	}
	h.publish(protocol.EventCommentCreated, uuidToString(workspace), "member", uuidToString(author), map[string]any{
		"comment":             commentToResponse(comment, nil, attachments),
		"issue_title":         issue.Title,
		"issue_assignee_type": textToPtr(issue.AssigneeType),
		"issue_assignee_id":   uuidToPtr(issue.AssigneeID),
		"issue_status":        issue.Status,
	})
	return nil
}
