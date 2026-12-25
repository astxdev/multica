// FORK: media access for the social publisher (internal/ext). The publisher
// lives outside this package, so it reaches attachments through these two
// methods instead of importing handler internals.
package handler

import (
	"context"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/multica-ai/multica/server/internal/util"
)

// socialMediaLinkTTL is how long the public link given to Meta stays valid.
// Meta fetches the image while processing the container, which takes seconds to
// a few minutes; this leaves room for retries without leaving the link open long.
const socialMediaLinkTTL = 30 * time.Minute

// SocialMediaURL returns an absolute, signed, time-limited URL Meta can fetch an
// attachment from, or "" when the server has no public address (MULTICA_PUBLIC_URL).
func (h *Handler) SocialMediaURL(_ context.Context, attachmentID string) string {
	base := strings.TrimRight(h.cfg.PublicURL, "/")
	if base == "" || !strings.HasPrefix(base, "https://") {
		// Meta only fetches https; a plain http base would be refused anyway.
		return ""
	}
	exp := time.Now().Add(socialMediaLinkTTL).Unix()
	return base + "/api/attachments/" + attachmentID + "/signed-download" +
		"?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + signAttachmentCapability(attachmentID, exp)
}

// SocialMediaData reads an attachment's bytes from storage and returns them
// with the original file name.
func (h *Handler) SocialMediaData(ctx context.Context, attachmentID string) ([]byte, string, error) {
	id, err := util.ParseUUID(attachmentID)
	if err != nil {
		return nil, "", err
	}
	att, err := h.Queries.GetAttachmentByIDOnly(ctx, id)
	if err != nil {
		return nil, "", err
	}
	reader, err := h.Storage.GetReader(ctx, h.Storage.KeyFromURL(att.Url))
	if err != nil {
		return nil, "", err
	}
	defer reader.Close()
	// 20 MiB is above Instagram's 8 MiB and Facebook's 10 MiB photo limits.
	data, err := io.ReadAll(io.LimitReader(reader, 20<<20))
	return data, att.Filename, err
}

// SocialPreviewPath returns a signed, time-limited, same-origin path to an
// attachment, for the client approval page.
func (h *Handler) SocialPreviewPath(attachmentID string) string {
	exp := time.Now().Add(socialMediaLinkTTL).Unix()
	return "/api/attachments/" + attachmentID + "/signed-download" +
		"?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + signAttachmentCapability(attachmentID, exp)
}
