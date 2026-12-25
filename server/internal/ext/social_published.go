// Moving a post's issue to "published" once every one of its posts is live.
package ext

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

// postIsLive matches a post that is on the network. A "scheduled" post is held
// by Meta, which publishes it on time without telling us.
const postIsLive = `(%[1]s.status = 'published' OR (%[1]s.status = 'scheduled' AND %[1]s.scheduled_for <= now()))`

// markPublished claims the issues whose posts are all live and reports each one
// once. An issue with a queued or failed post waits for it.
func (p *SocialPublisher) markPublished(ctx context.Context) error {
	if p.OnPublished == nil {
		return nil
	}
	rows, err := p.Pool.Query(ctx, `
		UPDATE ext_social_post SET issue_marked_at = now()
		WHERE issue_marked_at IS NULL AND issue_id IN (
			SELECT p.issue_id FROM ext_social_post p
			WHERE p.issue_marked_at IS NULL AND `+fmt.Sprintf(postIsLive, "p")+`
			  AND NOT EXISTS (SELECT 1 FROM ext_social_post o WHERE o.issue_id = p.issue_id AND NOT `+fmt.Sprintf(postIsLive, "o")+`)
			LIMIT 50)
		RETURNING workspace_id, issue_id`)
	if err != nil {
		return fmt.Errorf("claim published issues: %w", err)
	}
	type published struct{ Workspace, Issue pgtype.UUID }
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[published])
	if err != nil {
		return fmt.Errorf("read published issues: %w", err)
	}
	seen := map[published]bool{}
	for _, one := range all {
		if seen[one] {
			continue
		}
		seen[one] = true
		if err := p.OnPublished(ctx, one.Workspace, one.Issue); err != nil {
			slog.Error("social: could not mark the issue as published", "issue", util.UUIDToString(one.Issue), "error", err)
		}
	}
	return nil
}
