// The social publisher: a background worker that sends queued posts
// (ext_social_post) to Facebook and Instagram.
//
// Facebook posts are handed to Meta as soon as they are within its 30 day
// window, with the future time attached, so Meta publishes them. Instagram
// cannot schedule, so its posts wait here until they are due and are published
// at that moment. Temporary Meta failures are retried with a growing delay;
// anything else (an expired token, an invalid image) marks the post failed with
// the reason, and a person can retry it from the posts list.
package ext

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/multica-ai/multica/server/internal/util"
)

const (
	publisherInterval = 30 * time.Second
	publisherBatch    = 10
	maxPostAttempts   = 5
	// postLease keeps a claimed post away from other workers while it is sent;
	// if the process dies mid-send the post is tried again after the lease.
	postLease = 10 * time.Minute
	// Facebook posts are handed to Meta once they are inside this window.
	facebookHandoffWindow = 29 * 24 * time.Hour
)

// SocialPublisher sends queued posts to Meta.
type SocialPublisher struct {
	Pool    *pgxpool.Pool
	Meta    *Meta
	Secrets *SecretBox
	// MediaURL returns a public https URL Meta can fetch for an attachment, or ""
	// when the server has no public address configured (MULTICA_PUBLIC_URL).
	MediaURL func(ctx context.Context, attachmentID string) string
	// MediaData reads an attachment's bytes; it is the Facebook fallback when
	// there is no public URL. Injected because storage lives outside this package.
	MediaData func(ctx context.Context, attachmentID string) (data []byte, filename string, err error)
	// VideoURL returns a public https URL of a video attachment, or "". Meta only
	// receives reels by URL, so there is no upload fallback.
	VideoURL func(ctx context.Context, attachmentID string) string
	// OnPublished is told once when every post of an issue is live.
	OnPublished func(ctx context.Context, workspace, issue pgtype.UUID) error
}

// Run ticks the publisher until ctx is cancelled.
func (p *SocialPublisher) Run(ctx context.Context) {
	ticker := time.NewTicker(publisherInterval)
	defer ticker.Stop()
	for {
		if err := p.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("social: tick failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// duePost is a claimed post with what is needed to send it.
type duePost struct {
	ID, Workspace, Connection pgtype.UUID
	Platform, Caption         string
	Media                     []byte
	At                        time.Time
	Attempts                  int
}

// Tick claims the posts that are due and sends each one.
func (p *SocialPublisher) Tick(ctx context.Context) error {
	rows, err := p.Pool.Query(ctx, `
		UPDATE ext_social_post SET attempts = attempts + 1, next_attempt_at = now() + $1::interval, updated_at = now()
		WHERE id IN (
			SELECT id FROM ext_social_post
			WHERE status = 'queued' AND next_attempt_at <= now()
			  AND ((platform = 'facebook' AND scheduled_for <= now() + $2::interval)
			    OR (platform = 'instagram' AND scheduled_for <= now()))
			ORDER BY next_attempt_at LIMIT $3
			FOR UPDATE SKIP LOCKED)
		RETURNING id, workspace_id, connection_id, platform, caption, media, scheduled_for, attempts`,
		fmt.Sprintf("%d seconds", int(postLease.Seconds())), fmt.Sprintf("%d seconds", int(facebookHandoffWindow.Seconds())), publisherBatch)
	if err != nil {
		return fmt.Errorf("claim posts: %w", err)
	}
	var due []duePost
	for rows.Next() {
		var d duePost
		if err := rows.Scan(&d.ID, &d.Workspace, &d.Connection, &d.Platform, &d.Caption, &d.Media, &d.At, &d.Attempts); err != nil {
			rows.Close()
			return err
		}
		due = append(due, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range due {
		p.send(ctx, d)
	}
	return p.markPublished(ctx)
}

// send publishes one post and records the outcome.
func (p *SocialPublisher) send(ctx context.Context, d duePost) {
	externalID, scheduled, err := p.deliver(ctx, d)
	switch {
	case err == nil:
		status := "published"
		if scheduled {
			status = "scheduled"
		}
		p.finish(ctx, d, status, externalID, "", time.Time{})
	default:
		var me *MetaError
		if errors.As(err, &me) && me.Retryable() && d.Attempts < maxPostAttempts {
			// 2, 4, 8, 16 minutes: long enough for a Meta incident to pass.
			delay := time.Duration(1<<d.Attempts) * time.Minute
			p.finish(ctx, d, "queued", "", err.Error(), time.Now().Add(delay))
			return
		}
		slog.Warn("social: post failed", "post", util.UUIDToString(d.ID), "platform", d.Platform, "error", err)
		p.finish(ctx, d, "failed", "", err.Error(), time.Time{})
	}
}

// finish stores the outcome. retryAt is only set for a post that goes back to the queue.
func (p *SocialPublisher) finish(ctx context.Context, d duePost, status, externalID, errMsg string, retryAt time.Time) {
	next := retryAt
	if next.IsZero() {
		next = time.Now()
	}
	if _, err := p.Pool.Exec(ctx, `
		UPDATE ext_social_post SET status = $2, external_id = $3, error = $4, next_attempt_at = $5, updated_at = now()
		WHERE id = $1`, d.ID, status, externalID, errMsg, next); err != nil {
		slog.Error("social: could not record the outcome", "post", util.UUIDToString(d.ID), "error", err)
	}
}

// deliver talks to Meta. scheduled is true when Meta holds the post for later.
func (p *SocialPublisher) deliver(ctx context.Context, d duePost) (externalID string, scheduled bool, err error) {
	var tokenEnc []byte
	var pageID, igUser string
	err = p.Pool.QueryRow(ctx, `SELECT token_enc, page_id, ig_user_id FROM ext_social_connection WHERE id = $1 AND workspace_id = $2`, d.Connection, d.Workspace).Scan(&tokenEnc, &pageID, &igUser)
	if err != nil {
		return "", false, errors.New("a conexão do Facebook/Instagram foi removida")
	}
	token, err := p.Secrets.Open(tokenEnc)
	if err != nil {
		return "", false, err
	}
	media, err := parseSocialMedia(d.Media)
	if err != nil {
		return "", false, err
	}
	if video, reel := reelVideo(media); reel {
		return p.deliverReel(ctx, d, token, pageID, igUser, video)
	}
	switch d.Platform {
	case PlatformFacebook:
		items := make([]MetaMedia, 0, len(media))
		for _, m := range media {
			item, err := p.facebookMedia(ctx, m)
			if err != nil {
				return "", false, err
			}
			items = append(items, item)
		}
		out, err := p.Meta.PublishFacebook(ctx, token, pageID, d.Caption, items, d.At)
		return out.PostID, out.Scheduled, err
	case PlatformInstagram:
		if igUser == "" {
			return "", false, errors.New("a conexão não tem conta do Instagram")
		}
		urls := make([]string, 0, len(media))
		for _, m := range media {
			u := m.URL
			if u == "" {
				if p.MediaURL != nil {
					u = p.MediaURL(ctx, m.AttachmentID)
				}
				if u == "" {
					return "", false, errors.New("o Instagram precisa de URL pública para a imagem: defina MULTICA_PUBLIC_URL com o endereço público do servidor")
				}
			}
			urls = append(urls, u)
		}
		id, err := p.Meta.PublishInstagram(ctx, token, igUser, d.Caption, urls)
		return id, false, err
	}
	return "", false, fmt.Errorf("plataforma desconhecida: %s", d.Platform)
}

// deliverReel publishes a video post as a reel on either network.
func (p *SocialPublisher) deliverReel(ctx context.Context, d duePost, token, pageID, igUser string, video socialMedia) (externalID string, scheduled bool, err error) {
	var u string
	if p.VideoURL != nil {
		u = p.VideoURL(ctx, video.AttachmentID)
	}
	if u == "" {
		return "", false, errors.New("o reel precisa de URL pública para o vídeo: defina MULTICA_PUBLIC_URL com o endereço público do servidor")
	}
	switch d.Platform {
	case PlatformFacebook:
		out, err := p.Meta.PublishFacebookReel(ctx, token, pageID, d.Caption, u, d.At)
		return out.PostID, out.Scheduled, err
	case PlatformInstagram:
		if igUser == "" {
			return "", false, errors.New("a conexão não tem conta do Instagram")
		}
		id, err := p.Meta.PublishInstagramReel(ctx, token, igUser, d.Caption, u)
		return id, false, err
	}
	return "", false, fmt.Errorf("plataforma desconhecida: %s", d.Platform)
}

// facebookMedia prefers a public URL (Meta downloads it) and falls back to
// uploading the attachment's bytes.
func (p *SocialPublisher) facebookMedia(ctx context.Context, m socialMedia) (MetaMedia, error) {
	if m.URL != "" {
		return MetaMedia{URL: m.URL}, nil
	}
	if p.MediaURL != nil {
		if u := p.MediaURL(ctx, m.AttachmentID); u != "" {
			return MetaMedia{URL: u}, nil
		}
	}
	if p.MediaData == nil {
		return MetaMedia{}, errors.New("não foi possível ler a imagem anexada")
	}
	data, name, err := p.MediaData(ctx, m.AttachmentID)
	if err != nil {
		return MetaMedia{}, fmt.Errorf("não foi possível ler a imagem anexada: %w", err)
	}
	return MetaMedia{Data: data, Filename: name}, nil
}
