// FORK: media access for the social publisher (internal/ext). The publisher
// lives outside this package, so it reaches attachments through these two
// methods instead of importing handler internals.
package handler

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/multica-ai/multica/server/internal/ext"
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
	return base + "/api/ext-media/" + attachmentID + ".jpg" +
		"?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + signAttachmentCapability(attachmentID, exp)
}

// SocialVideoURL returns an absolute, signed, time-limited URL Meta can fetch a
// video attachment from, or "" without a public https address. It reuses the
// signed download route, which serves the original bytes with Range support.
func (h *Handler) SocialVideoURL(_ context.Context, attachmentID string) string {
	base := strings.TrimRight(h.cfg.PublicURL, "/")
	if !strings.HasPrefix(base, "https://") {
		return ""
	}
	return base + h.SocialPreviewPath(attachmentID)
}

// ServeSocialJPEG serves an attachment as JPEG to whoever holds its signed link.
func (h *Handler) ServeSocialJPEG(w http.ResponseWriter, r *http.Request) {
	attachmentID, query := chi.URLParam(r, "id"), r.URL.Query()
	if !verifyAttachmentCapability(attachmentID, query.Get("exp"), query.Get("sig"), "", time.Now()) {
		writeError(w, http.StatusForbidden, "invalid or expired download link")
		return
	}
	if h.Storage == nil {
		writeError(w, http.StatusServiceUnavailable, "storage not configured")
		return
	}
	data, _, err := h.SocialMediaData(r.Context(), attachmentID)
	if err != nil {
		writeError(w, http.StatusNotFound, "attachment not found")
		return
	}
	out, contentType, err := ext.AsJPEG(data)
	if err != nil {
		slog.Warn("social: could not convert the image", "attachment", attachmentID, "error", err)
		writeError(w, http.StatusUnsupportedMediaType, "image could not be converted")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(out)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(out)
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
