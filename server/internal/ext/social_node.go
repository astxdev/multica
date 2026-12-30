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

// mediaVideo marks a video entry. Images carry no type, so posts queued or
// approved before videos existed keep the same JSON and content hash.
const mediaVideo = "video"

// socialMedia is one entry of ext_social_post.media.
type socialMedia struct {
	AttachmentID string `json:"attachment_id,omitempty"`
	URL          string `json:"url,omitempty"`
	Type         string `json:"type,omitempty"`
}

// reelVideo returns the video of a reel post. A video is always alone: see issueMedia.
func reelVideo(media []socialMedia) (socialMedia, bool) {
	if len(media) == 1 && media[0].Type == mediaVideo {
		return media[0], true
	}
	return socialMedia{}, false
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

// issueMedia lists the media of a post: the images of the art, oldest first, or
// the one video of a reel. The latest delivery wins: the newest agent comment
// or Figma export with media, unless media was attached to the issue itself
// after it. A video
// delivery outranks image ones, so a check frame posted later by the editor
// does not turn the reel into a still. Without an agent delivery, the media
// attached to the issue is used. Media in people's comments is never published:
// it is usually references and screenshots.
func issueMedia(ctx context.Context, tx db.DBTX, ws, issue pgtype.UUID) ([]socialMedia, error) {
	rows, err := tx.Query(ctx, `
		WITH media AS (
			SELECT id, comment_id, issue_id, created_at, content_type IN ('video/mp4', 'video/quicktime') AS video
			FROM attachment
			WHERE workspace_id = $1 AND (content_type LIKE 'image/%' OR content_type IN ('video/mp4', 'video/quicktime'))
		), delivery AS (
			SELECT c.id, c.created_at, bool_or(m.video) AS video
			FROM comment c JOIN media m ON m.comment_id = c.id
			WHERE c.workspace_id = $1 AND c.issue_id = $2
			  AND (c.author_type = 'agent' OR EXISTS (
				SELECT 1 FROM ext_figma_export f WHERE f.workspace_id = $1 AND f.comment_id = c.id))
			GROUP BY c.id, c.created_at
			ORDER BY bool_or(m.video) DESC, c.created_at DESC, c.id DESC LIMIT 1
		), direct AS (
			SELECT id, created_at, video FROM media
			WHERE issue_id = $2 AND comment_id IS NULL
			  AND created_at > COALESCE((SELECT created_at FROM delivery), '-infinity')
			  AND (video OR NOT COALESCE((SELECT video FROM delivery), false))
		)
		SELECT id::text, video FROM (
			SELECT id, created_at, video FROM direct
			UNION ALL
			SELECT m.id, m.created_at, m.video FROM media m JOIN delivery d ON m.comment_id = d.id
			WHERE NOT EXISTS (SELECT 1 FROM direct)
		) art
		ORDER BY created_at, id`, ws, issue)
	if err != nil {
		return nil, err
	}
	type row struct {
		ID    string
		Video bool
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return nil, err
	}
	out := make([]socialMedia, 0, len(found))
	var video *socialMedia
	for _, f := range found {
		if f.Video {
			// Oldest first, so the last one seen is the newest cut.
			video = &socialMedia{AttachmentID: f.ID, Type: mediaVideo}
			continue
		}
		out = append(out, socialMedia{AttachmentID: f.ID})
	}
	if video != nil {
		return []socialMedia{*video}, nil
	}
	return out, nil
}

// checkConnectionProject stops a flow from publishing one client's post on
// another's accounts. It returns the problem in pt-BR, or "" when all is well.
func checkConnectionProject(ctx context.Context, tx pgx.Tx, ws, connection pgtype.UUID, children []childIssue) (string, error) {
	ids := make([]pgtype.UUID, 0, len(children))
	for _, c := range children {
		if c.Status != "cancelled" {
			ids = append(ids, c.ID)
		}
	}
	var wrong bool
	// A tied connection only takes posts of its project; a project with its own
	// connection cannot use a connection that is not tied to it.
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM issue i, ext_social_connection conn
			WHERE conn.id = $2 AND conn.workspace_id = $1 AND i.workspace_id = $1 AND i.id = ANY($3)
			  AND i.project_id IS DISTINCT FROM conn.project_id
			  AND (conn.project_id IS NOT NULL OR EXISTS (
				SELECT 1 FROM ext_social_connection own WHERE own.workspace_id = $1 AND own.project_id = i.project_id))
		)`, ws, connection, ids).Scan(&wrong)
	if err != nil {
		return "", fmt.Errorf("check connection project: %w", err)
	}
	if wrong {
		return "a conta escolhida no nó não é a do projeto destes posts: confira a conexão em Configurações > Redes sociais", nil
	}
	return "", nil
}

// planPosts validates every sub-issue that was not cancelled. It never queues a
// partial batch: one problem is reported for each broken issue and the caller
// fails the node, so the person fixes the issues and retries the run.
func planPosts(ctx context.Context, tx pgx.Tx, ws pgtype.UUID, children []childIssue, hasInstagram bool, now time.Time) ([]plannedPost, []string, error) {
	var posts []plannedPost
	var problems []string
	for _, c := range children {
		if c.Status == "cancelled" || c.Status == "published" {
			continue // rejected by the reviewer, or already on the networks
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
			fail("o Instagram precisa de imagem ou vídeo: anexe a arte ou o MP4 na issue")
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

// publishSocial runs a publish_social node over the sub-issues of the source step.
//
// With client approval required, each post is queued as soon as its sub-issue is
// finished and the client approved its current content, without waiting for the
// rest of the batch. A queued post is settled: it is neither checked nor queued
// again, and later edits do not reach it. The node completes once every
// sub-issue is queued, published or cancelled.
//
// Without approval, and in a test run (which only validates), the node waits for
// every sub-issue and handles the whole batch at once, queuing nothing if one
// post is broken. Rows are written in the transaction that advances the run, so
// a crash cannot leave a post half queued.
func (e *FlowEngine) publishSocial(ctx context.Context, tx pgx.Tx, run flowRun, node FlowNode) (stepResult, error) {
	children, failure, err := sourceChildren(ctx, tx, run.id, run.ws, node.Field)
	if err != nil {
		return stepResult{}, err
	}
	if failure != "" {
		return failed(failure), nil
	}
	perPost := e.RequireClientApproval && !run.test
	allFinished := childrenFinished(children)
	if !perPost && !allFinished {
		return stepResult{}, nil
	}
	queued, err := queuedPosts(ctx, tx, run.id)
	if err != nil {
		return stepResult{}, err
	}
	var ready []childIssue
	for _, c := range children {
		if _, done := queued[c.ID]; !done && subIssueFinished(c.Status) {
			ready = append(ready, c)
		}
	}
	if len(ready) == 0 && !allFinished {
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
	problem, err := checkConnectionProject(ctx, tx, run.ws, connID, ready)
	if err != nil {
		return stepResult{}, err
	}
	if problem != "" {
		return failed(problem), nil
	}
	posts, problems, err := planPosts(ctx, tx, run.ws, ready, igUser != "", e.now())
	if err != nil {
		return stepResult{}, err
	}
	broken := func() stepResult {
		return failed("corrija estes posts e tente de novo: " + strings.Join(problems, "; "))
	}
	if !perPost && len(problems) > 0 {
		return broken(), nil
	}
	waiting := false
	for _, p := range posts {
		if perPost {
			// Never queue without the client's approval of this exact content.
			ok, err := isApproved(ctx, tx, run.ws, p.Issue, p.Hash)
			if err != nil {
				return stepResult{}, err
			}
			if !ok {
				waiting = true
				continue
			}
		}
		if !run.test { // a test run must never publish
			if err := queuePost(ctx, tx, run, connID, p); err != nil {
				return stepResult{}, err
			}
		}
		queued[p.Issue] = queuedPost{Platforms: p.Platforms, At: p.At, Images: len(p.Media)}
	}
	// Failing commits the transaction, so approved posts stay queued.
	if allFinished && len(problems) > 0 {
		return broken(), nil
	}
	if waiting || !allFinished {
		return stepResult{}, nil
	}
	summary := make([]any, 0, len(queued))
	total := 0
	for _, c := range children {
		q, ok := queued[c.ID]
		if !ok {
			continue
		}
		summary = append(summary, map[string]any{
			"issue": util.UUIDToString(c.ID), "plataformas": q.Platforms, "publicar_em": q.At.Format(time.RFC3339), "imagens": q.Images,
		})
		if !run.test {
			total += len(q.Platforms)
		}
	}
	return finished(map[string]any{
		"enfileirados": total, "posts": summary, "conexao": connName, "simulado": run.test,
	}), nil
}

// queuedPost is one issue already in the publishing queue of a run.
type queuedPost struct {
	Platforms []string
	At        time.Time
	Images    int
}

// queuedPosts lists, per issue, what this run already queued.
func queuedPosts(ctx context.Context, tx pgx.Tx, runID pgtype.UUID) (map[pgtype.UUID]queuedPost, error) {
	rows, err := tx.Query(ctx, `SELECT issue_id, platform, scheduled_for, media FROM ext_social_post WHERE run_id = $1 ORDER BY platform`, runID)
	if err != nil {
		return nil, fmt.Errorf("list queued posts: %w", err)
	}
	type row struct {
		Issue    pgtype.UUID
		Platform string
		At       time.Time
		Media    []byte
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return nil, fmt.Errorf("read queued posts: %w", err)
	}
	out := make(map[pgtype.UUID]queuedPost, len(found))
	for _, r := range found {
		media, err := parseSocialMedia(r.Media)
		if err != nil {
			return nil, err
		}
		q := out[r.Issue]
		q.Platforms, q.At, q.Images = append(q.Platforms, r.Platform), r.At, len(media)
		out[r.Issue] = q
	}
	return out, nil
}

// queuePost adds one row per platform to the publishing queue.
func queuePost(ctx context.Context, tx pgx.Tx, run flowRun, connID pgtype.UUID, p plannedPost) error {
	mediaJSON, err := json.Marshal(p.Media)
	if err != nil {
		return err
	}
	for _, platform := range p.Platforms {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ext_social_post (workspace_id, connection_id, run_id, issue_id, platform, caption, media, scheduled_for)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (run_id, issue_id, platform) DO NOTHING`,
			run.ws, connID, run.id, p.Issue, platform, p.Caption, mediaJSON, p.At); err != nil {
			return fmt.Errorf("queue post: %w", err)
		}
	}
	return nil
}

// parseSocialMedia decodes ext_social_post.media.
func parseSocialMedia(raw []byte) ([]socialMedia, error) {
	var out []socialMedia
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("lista de imagens inválida: %w", err)
	}
	return out, nil
}
