// The publish_social flow node: turns the approved sub-issues of an agent step
// into rows of the social publishing queue (ext_social_post). The publisher
// (social_publisher.go) sends them to Facebook and Instagram.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// maxPastPublishAge is how far in the past a post's time may be before the node
// treats it as a mistake instead of "publish now".
const maxPastPublishAge = time.Hour

// childIssue is a sub-issue created by an agent step.
type childIssue struct {
	ID          pgtype.UUID
	Status      string
	Title       string
	Description string
}

// sourceChildren lists the sub-issues of the issue that the flow step sourceNode
// created. failure is a pt-BR message for the run when the step cannot be used
// (not run yet, or it created no sub-issues); err is an infrastructure error.
func sourceChildren(ctx context.Context, tx pgx.Tx, runID, ws pgtype.UUID, sourceNode string) (children []childIssue, failure string, err error) {
	var sourceIssue pgtype.UUID
	err = tx.QueryRow(ctx, `SELECT issue_id FROM ext_flow_node_run WHERE run_id = $1 AND node_id = $2 AND status = 'completed'`, runID, sourceNode).Scan(&sourceIssue)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !sourceIssue.Valid) {
		return nil, fmt.Sprintf("o passo %q ainda não rodou ou não tem issue", sourceNode), nil
	}
	if err != nil {
		return nil, "", err
	}
	rows, err := tx.Query(ctx, `SELECT id, status, title, COALESCE(description, '') FROM issue WHERE workspace_id = $1 AND parent_issue_id = $2 ORDER BY created_at, id`, ws, sourceIssue)
	if err != nil {
		return nil, "", fmt.Errorf("list sub-issues: %w", err)
	}
	children, err = pgx.CollectRows(rows, pgx.RowToStructByPos[childIssue])
	if err != nil {
		return nil, "", fmt.Errorf("read sub-issues: %w", err)
	}
	if len(children) == 0 {
		return nil, fmt.Sprintf("o passo %q não criou sub-issues: peça no prompt dele para criar cada item como sub-issue da própria issue (multica issue create --parent)", sourceNode), nil
	}
	return children, "", nil
}

// childrenFinished reports whether every sub-issue is done with (see subIssueFinished).
func childrenFinished(children []childIssue) bool {
	for _, c := range children {
		if !subIssueFinished(c.Status) {
			return false
		}
	}
	return true
}

// socialMedia is one entry of ext_social_post.media.
type socialMedia struct {
	AttachmentID string `json:"attachment_id,omitempty"`
	URL          string `json:"url,omitempty"`
}

// plannedPost is a post validated and ready to be queued.
type plannedPost struct {
	Issue     pgtype.UUID
	Title     string
	Caption   string
	Platforms []string
	At        time.Time
	Media     []socialMedia
	// Hash identifies the content for the client approval.
	Hash string
}

// issueImages lists the images attached to an issue or to its comments, oldest first.
// This is where the designer's art lands when it is pasted into the issue.
func issueImages(ctx context.Context, tx db.DBTX, ws, issue pgtype.UUID) ([]socialMedia, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text FROM attachment
		WHERE workspace_id = $1 AND content_type LIKE 'image/%'
		  AND (issue_id = $2 OR comment_id IN (SELECT id FROM comment WHERE issue_id = $2))
		ORDER BY created_at, id`, ws, issue)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := make([]socialMedia, 0, len(ids))
	for _, id := range ids {
		out = append(out, socialMedia{AttachmentID: id})
	}
	return out, nil
}

// planPosts validates every sub-issue that was not cancelled. It never queues a
// partial batch: one problem is reported for each broken issue and the caller
// fails the node, so the person fixes the issues and retries the run.
func planPosts(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, children []childIssue, hasInstagram bool, now time.Time) ([]plannedPost, []string, error) {
	var posts []plannedPost
	var problems []string
	for _, c := range children {
		if c.Status == "cancelled" {
			continue // rejected by the reviewer
		}
		fail := func(format string, args ...any) {
			problems = append(problems, fmt.Sprintf("%q: %s", c.Title, fmt.Sprintf(format, args...)))
		}
		block, err := ParsePostBlock(c.Description)
		if err != nil {
			fail("%s", err.Error())
			continue
		}
		platforms, err := block.PlatformsFor(hasInstagram)
		if err != nil {
			fail("%s", err.Error())
			continue
		}
		if now.Sub(block.PublishAt) > maxPastPublishAge {
			fail("o horário de publicação já passou (%s)", block.PublishAt.Format(time.RFC3339))
			continue
		}
		content, err := buildContent(ctx, tx, ws, c.ID, block)
		if err != nil {
			return nil, nil, err
		}
		media := content.Media
		if len(media) > maxCarouselItems {
			fail("são %d imagens e o máximo é %d", len(media), maxCarouselItems)
			continue
		}
		if len(media) == 0 && contains(platforms, PlatformInstagram) {
			fail("o Instagram precisa de imagem: anexe a arte na issue")
			continue
		}
		posts = append(posts, plannedPost{Issue: c.ID, Title: c.Title, Caption: block.Caption, Platforms: platforms, At: block.PublishAt, Media: media, Hash: content.hash()})
	}
	return posts, problems, nil
}

func contains(list []string, item string) bool {
	for _, v := range list {
		if v == item {
			return true
		}
	}
	return false
}

// publishSocial runs a publish_social node. Like commentChildren it waits for
// every sub-issue of the source step to be finished, then plans all posts and
// queues them in the same transaction that completes the node, so a crash
// cannot leave a half-queued batch. In a test run it only validates.
func (e *FlowEngine) publishSocial(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode) (stepResult, error) {
	children, failure, err := sourceChildren(ctx, tx, run.id, run.ws, node.Field)
	if err != nil {
		return stepResult{}, err
	}
	if failure != "" {
		return failed(failure), nil
	}
	if !childrenFinished(children) {
		return stepResult{}, nil
	}
	connID, err := util.ParseUUID(strings.TrimSpace(node.Value))
	if err != nil {
		return failed("conexão do Facebook/Instagram inválida"), nil
	}
	var igUser, connName string
	err = tx.QueryRow(ctx, `SELECT ig_user_id, name FROM ext_social_connection WHERE id = $1 AND workspace_id = $2`, connID, run.ws).Scan(&igUser, &connName)
	if errors.Is(err, pgx.ErrNoRows) {
		return failed("a conexão do Facebook/Instagram não existe mais: escolha outra no nó"), nil
	}
	if err != nil {
		return stepResult{}, err
	}
	now := e.now()
	posts, problems, err := planPosts(ctx, tx, run.ws, children, igUser != "", now)
	if err != nil {
		return stepResult{}, err
	}
	if len(problems) > 0 {
		return failed("corrija estes posts e tente de novo: " + strings.Join(problems, "; ")), nil
	}
	// Never queue without the client's approval: wait until every post has one.
	if e.RequireClientApproval && !run.test {
		for _, p := range posts {
			ok, err := isApproved(ctx, tx, run.ws, p.Issue, p.Hash)
			if err != nil {
				return stepResult{}, err
			}
			if !ok {
				return stepResult{}, nil
			}
		}
	}
	summary := make([]any, 0, len(posts))
	queued := 0
	for _, p := range posts {
		summary = append(summary, map[string]any{
			"issue": util.UUIDToString(p.Issue), "plataformas": p.Platforms, "publicar_em": p.At.Format(time.RFC3339), "imagens": len(p.Media),
		})
		if run.test {
			continue // a test run must never publish
		}
		mediaJSON, err := json.Marshal(p.Media)
		if err != nil {
			return stepResult{}, err
		}
		for _, platform := range p.Platforms {
			tag, err := tx.Exec(ctx, `
				INSERT INTO ext_social_post (workspace_id, connection_id, run_id, issue_id, platform, caption, media, scheduled_for)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (run_id, issue_id, platform) DO NOTHING`,
				run.ws, connID, run.id, p.Issue, platform, p.Caption, mediaJSON, p.At)
			if err != nil {
				return stepResult{}, fmt.Errorf("queue post: %w", err)
			}
			queued += int(tag.RowsAffected())
		}
	}
	return finished(map[string]any{
		"enfileirados": queued, "posts": summary, "conexao": connName, "simulado": run.test,
	}), nil
}

// parseSocialMedia decodes ext_social_post.media.
func parseSocialMedia(raw []byte) ([]socialMedia, error) {
	var out []socialMedia
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("lista de imagens inválida: %w", err)
	}
	return out, nil
}
