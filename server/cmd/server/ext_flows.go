// FORK: wiring between the flow executor (internal/ext) and the upstream
// issue service. It lives here because internal/ext cannot import
// internal/service (service already imports ext).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/ext"
	"github.com/multica-ai/multica/server/internal/handler"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// startFlowEngine starts the flow executor for the lifetime of the process.
// It does nothing while the ext_flows flag is off.
func startFlowEngine(pool *pgxpool.Pool, flags *featureflag.Service, issues *service.IssueService, tasks *service.TaskService, mail *service.EmailService, statuses *handler.Handler) {
	if pool == nil || flags == nil || issues == nil || tasks == nil || !flags.IsEnabled(context.Background(), ext.FlagFlows, false) {
		return
	}
	engine := &ext.FlowEngine{
		Pool:                  pool,
		NextRun:               service.ComputeNextRun,
		RequireClientApproval: flags.IsEnabled(context.Background(), ext.FlagClientApproval, false),
		Go:                    func(f func()) { go f() },
		CancelTask: func(ctx context.Context, taskID pgtype.UUID) error {
			_, err := tasks.CancelTask(ctx, taskID)
			return err
		},
		CommentOnIssue: func(ctx context.Context, in ext.IssueComment) error {
			return commentAndMention(ctx, pool, tasks, in)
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
	if engine.RequireClientApproval && statuses != nil {
		engine.Hermes = ext.HermesFromEnv()
		engine.SendToReview = statuses.SendIssueToClientReview
		engine.Art = newArtSync(pool, statuses)
	}
	go engine.Run(context.Background())
	if mail != nil {
		notifier := &ext.FlowNotifier{Pool: pool, Send: mail.SendHTML, AppURL: strings.TrimSpace(os.Getenv("FRONTEND_ORIGIN"))}
		go notifier.Run(context.Background())
	}
}

// newArtSync refreshes posts from Figma. It is nil without file storage, where
// there is no art to keep up to date.
func newArtSync(pool *pgxpool.Pool, files *handler.Handler) *ext.ArtSync {
	if pool == nil || files == nil || files.Storage == nil {
		return nil
	}
	return &ext.ArtSync{DB: pool, Figma: ext.NewFigma(), Media: files.SocialMediaData, Deliver: files.DeliverArt}
}

// startSocialPublisher starts the worker that sends queued posts to Facebook and
// Instagram. It does nothing while the ext_flows flag is off or EXT_SECRETS_KEY
// is not set (without the key no token can have been stored either).
func startSocialPublisher(pool *pgxpool.Pool, flags *featureflag.Service, media *handler.Handler) {
	if pool == nil || flags == nil || media == nil || !flags.IsEnabled(context.Background(), ext.FlagFlows, false) {
		return
	}
	box, err := ext.SecretBoxFromEnv()
	if err != nil {
		slog.Info("social: publisher disabled", "reason", err.Error())
		return
	}
	publisher := &ext.SocialPublisher{
		Pool:        pool,
		Meta:        ext.NewMeta(),
		Secrets:     box,
		MediaURL:    media.SocialMediaURL,
		MediaData:   media.SocialMediaData,
		VideoURL:    media.SocialVideoURL,
		OnPublished: media.MarkIssuePublished,
	}
	go publisher.Run(context.Background())
}

// startApprovalReminder starts the worker that reminds clients of unanswered
// approval links. It needs the flag and the Hermes variables.
func startApprovalReminder(pool *pgxpool.Pool, flags *featureflag.Service) {
	if pool == nil || flags == nil || !flags.IsEnabled(context.Background(), ext.FlagClientApproval, false) {
		return
	}
	hermes := ext.HermesFromEnv()
	if hermes == nil {
		slog.Info("client approval: WhatsApp sending disabled", "reason", "EXT_HERMES_WEBHOOK_URL, EXT_HERMES_WEBHOOK_SECRET or MULTICA_APP_URL not set")
		return
	}
	go (&ext.ApprovalReminder{DB: pool, Hermes: hermes}).Run(context.Background())
}

// commentAndMention posts the flow's comment on an issue and wakes the
// mentioned agent on it, the way an @mention typed by a member would.
//
// It is idempotent per (issue, in.Marker): the engine retries a whole node
// after a crash, so an existing comment is reused and the agent is only
// enqueued if no task was ever triggered by that comment.
func commentAndMention(ctx context.Context, pool *pgxpool.Pool, tasks *service.TaskService, in ext.IssueComment) error {
	issue, err := tasks.Queries.GetIssue(ctx, in.IssueID)
	if err != nil {
		return err
	}
	var commentID pgtype.UUID
	err = pool.QueryRow(ctx, `SELECT id FROM comment WHERE issue_id = $1 AND content LIKE '%' || $2 || '%' ORDER BY created_at LIMIT 1`, in.IssueID, in.Marker).Scan(&commentID)
	if errors.Is(err, pgx.ErrNoRows) {
		comment, cerr := tasks.Queries.CreateComment(ctx, db.CreateCommentParams{
			IssueID:     in.IssueID,
			WorkspaceID: in.WorkspaceID,
			AuthorType:  "member",
			AuthorID:    in.AuthorID,
			Content:     in.Content,
			Type:        "comment",
		})
		if cerr != nil {
			return cerr
		}
		commentID = comment.ID
		tasks.Bus.Publish(events.Event{
			Type:        protocol.EventCommentCreated,
			WorkspaceID: util.UUIDToString(in.WorkspaceID),
			ActorType:   "member",
			ActorID:     util.UUIDToString(in.AuthorID),
			Payload: map[string]any{
				"comment": map[string]any{
					"id":          util.UUIDToString(comment.ID),
					"issue_id":    util.UUIDToString(comment.IssueID),
					"author_type": comment.AuthorType,
					"author_id":   util.UUIDToString(comment.AuthorID),
					"content":     comment.Content,
					"type":        comment.Type,
					"created_at":  comment.CreatedAt.Time.Format("2006-01-02T15:04:05Z"),
				},
				"issue_title":  issue.Title,
				"issue_status": issue.Status,
			},
		})
	} else if err != nil {
		return err
	}
	var woke bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agent_task_queue WHERE trigger_comment_id = $1 AND agent_id = $2)`, commentID, in.AgentID).Scan(&woke); err != nil {
		return err
	}
	if woke {
		return nil
	}
	if _, err := tasks.EnqueueTaskForMention(ctx, issue, in.AgentID, commentID); err != nil && !errors.Is(err, service.ErrDuplicatePendingTask) {
		return err
	}
	return nil
}

// commentClientDecision writes the client's answer on the post issue and moves
// it: done when approved, cancelled when rejected, blocked when changes are
// asked. With the auto adjust flag on, a change request also wakes the agent
// that made the art; otherwise no agent is woken by the client's text.
func commentClientDecision(pool *pgxpool.Pool, bus *events.Bus, tasks *service.TaskService, flags *featureflag.Service, apply func(context.Context, pgtype.UUID, pgtype.UUID, ext.ClientAnswer) error) func(context.Context, ext.ClientDecision) error {
	return func(ctx context.Context, d ext.ClientDecision) error {
		content := ext.DecisionComment(d)
		var adjuster pgtype.UUID
		if d.Answer == ext.AnswerChanges && ext.AutoAdjustEnabled(ctx, flags) {
			id, name, ok, err := ext.DeliveryAgent(ctx, pool, d.WorkspaceID, d.IssueID)
			if err != nil {
				slog.Error("client approval: no automatic adjustment", "error", err)
			} else if ok {
				adjuster = id
				content += "\n\n" + ext.AdjustRequest(id, name)
			}
		}
		queries := db.New(pool)
		issue, err := queries.GetIssue(ctx, d.IssueID)
		if err != nil {
			return err
		}
		// post writes a comment on the post issue in the name of who sent the link.
		post := func(text string) (db.Comment, error) {
			comment, err := queries.CreateComment(ctx, db.CreateCommentParams{
				IssueID:     d.IssueID,
				WorkspaceID: d.WorkspaceID,
				AuthorType:  "member",
				AuthorID:    d.RequestedBy,
				Content:     text,
				Type:        "comment",
			})
			if err != nil {
				return db.Comment{}, err
			}
			bus.Publish(events.Event{
				Type:        protocol.EventCommentCreated,
				WorkspaceID: util.UUIDToString(d.WorkspaceID),
				ActorType:   "member",
				ActorID:     util.UUIDToString(d.RequestedBy),
				Payload: map[string]any{
					"comment": map[string]any{
						"id":          util.UUIDToString(comment.ID),
						"issue_id":    util.UUIDToString(comment.IssueID),
						"author_type": comment.AuthorType,
						"author_id":   util.UUIDToString(comment.AuthorID),
						"content":     comment.Content,
						"type":        comment.Type,
						"created_at":  comment.CreatedAt.Time.Format("2006-01-02T15:04:05Z"),
					},
					"issue_title":  issue.Title,
					"issue_status": issue.Status,
				},
			})
			return comment, nil
		}
		comment, err := post(content)
		if err != nil {
			return err
		}
		if err := apply(ctx, d.WorkspaceID, d.IssueID, d.Answer); err != nil || !adjuster.Valid {
			return err
		}
		// After the status change, so the agent's own updates come last.
		if _, err := tasks.EnqueueTaskForMention(ctx, issue, adjuster, comment.ID); err != nil && !errors.Is(err, service.ErrDuplicatePendingTask) {
			// The request above reads as if the agent were working on it.
			if _, noteErr := post("⚠️ Não consegui acionar o agente para este ajuste: confira o runtime dele e mencione-o de novo, ou ajuste à mão."); noteErr != nil {
				slog.Error("client approval: could not report the failed adjustment", "error", noteErr)
			}
			return fmt.Errorf("start the adjustment: %w", err)
		}
		return nil
	}
}
