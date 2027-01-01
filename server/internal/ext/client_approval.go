// Client approval of social posts. A workspace owner or admin creates a link for
// one post issue; the client opens it, sees the art and the caption, and
// approves or asks for changes. While ext_client_approval is on, the
// publish_social node only queues posts that have an approval matching their
// current content, so editing a post after approval voids the approval.
package ext

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// Approval states.
const (
	approvalPending  = "pending"
	approvalApproved = "approved"
	approvalChanges  = "changes_requested"
	approvalRejected = "rejected"
)

// clientApprovalTTL is how long a link can be answered.
const clientApprovalTTL = 7 * 24 * time.Hour

// postContent is what the client sees and what the approval is bound to.
type postContent struct {
	Post  SocialPost
	Media []socialMedia
}

// hash identifies the content. Platforms are hashed as written in the post
// block, so the same post hashes the same with any connection.
func (c postContent) hash() string {
	platforms := slices.Clone(c.Post.Platforms)
	slices.Sort(platforms)
	platforms = slices.Compact(platforms)
	raw, _ := json.Marshal([]any{c.Post.Caption, c.Post.PublishAt.Unix(), platforms, c.Media})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// buildContent joins the post block with the media that would be published. A
// reel keeps only its video.
func buildContent(ctx context.Context, q db.DBTX, ws, issue pgtype.UUID, block SocialPost) (postContent, error) {
	media, err := issueMedia(ctx, q, ws, issue)
	if err != nil {
		return postContent{}, err
	}
	if _, reel := reelVideo(media); !reel {
		for _, u := range block.ImageURLs {
			media = append(media, socialMedia{URL: u})
		}
	}
	return postContent{Post: block, Media: media}, nil
}

// currentContentHash hashes the post as it is now. It is empty, matching no
// link, when the issue has no readable post block anymore.
func currentContentHash(ctx context.Context, q db.DBTX, ws, issue pgtype.UUID) (string, error) {
	var description string
	err := q.QueryRow(ctx, `SELECT COALESCE(description, '') FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).Scan(&description)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read post issue: %w", err)
	}
	block, err := ParsePostBlock(description)
	if err != nil {
		return "", nil
	}
	content, err := buildContent(ctx, q, ws, issue, block)
	if err != nil {
		return "", err
	}
	return content.hash(), nil
}

// isApproved reports whether the client approved exactly this content.
func isApproved(ctx context.Context, q db.DBTX, ws, issue pgtype.UUID, contentHash string) (bool, error) {
	var status, approved string
	err := q.QueryRow(ctx, `SELECT status, content_hash FROM ext_client_approval
		WHERE workspace_id = $1 AND issue_id = $2 AND status <> 'cancelled'
		ORDER BY created_at DESC, id LIMIT 1`, ws, issue).Scan(&status, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read client approval: %w", err)
	}
	// Only the newest link counts: a later request for changes overrides an
	// earlier approval.
	return status == approvalApproved && approved == contentHash, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *API) mountClientApprovals(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagClientApproval))
		r.Get("/client-approvals", a.listClientApprovals)
		r.Post("/client-approvals", a.createClientApproval)
		r.Get("/client-approvals/candidates", a.listApprovalCandidates)
		r.Post("/client-approvals/batch", a.createApprovalBatch)
		r.Delete("/client-approvals/{id}", a.cancelClientApproval)
		a.mountFigma(r)
	})
}

// ClientApproval is a link as the team sees it. Path is only set on creation.
// Current is false when the post changed since the link was made.
type ClientApproval struct {
	ID           string     `json:"id"`
	IssueID      string     `json:"issue_id"`
	ContactName  string     `json:"contact_name"`
	ContactPhone string     `json:"contact_phone"`
	Status       string     `json:"status"`
	Feedback     string     `json:"feedback"`
	ExpiresAt    time.Time  `json:"expires_at"`
	DecidedAt    *time.Time `json:"decided_at"`
	CreatedAt    time.Time  `json:"created_at"`
	Path         string     `json:"path,omitempty"`
	Current      bool       `json:"current"`
	SentAt       *time.Time `json:"sent_at"`
	RemindedAt   *time.Time `json:"reminded_at"`
	SendError    string     `json:"send_error"`
	contentHash  string
}

const clientApprovalColumns = `id::text, issue_id::text, contact_name, contact_phone, status, feedback, expires_at, decided_at, created_at, content_hash, sent_at, reminded_at, send_error`

func scanClientApproval(row pgx.Row) (ClientApproval, error) {
	var c ClientApproval
	err := row.Scan(&c.ID, &c.IssueID, &c.ContactName, &c.ContactPhone, &c.Status, &c.Feedback, &c.ExpiresAt, &c.DecidedAt, &c.CreatedAt, &c.contentHash, &c.SentAt, &c.RemindedAt, &c.SendError)
	return c, err
}

// createClientApproval makes a new link for a post issue and voids the ones
// still waiting for an answer.
func (a *API) createClientApproval(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		IssueID   string `json:"issue_id"`
		ContactID string `json:"contact_id"`
		// Send also delivers the link by WhatsApp.
		Send bool `json:"send"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if in.Send && a.Hermes == nil {
		respondError(w, http.StatusUnprocessableEntity, "o envio pelo WhatsApp não está configurado")
		return
	}
	issue, err := util.ParseUUID(in.IssueID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid issue_id")
		return
	}
	var contact pgtype.UUID
	if in.ContactID != "" {
		if contact, err = util.ParseUUID(in.ContactID); err != nil {
			respondError(w, http.StatusBadRequest, "invalid contact_id")
			return
		}
	}

	ctx := r.Context()
	var status, description string
	var project pgtype.UUID
	err = a.DB.QueryRow(ctx, `SELECT status, COALESCE(description, ''), project_id FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).Scan(&status, &description, &project)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "issue not found")
		return
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to load issue")
		return
	case status != externalReview:
		respondError(w, http.StatusUnprocessableEntity, "mova a issue para revisão externa antes de enviar para o cliente")
		return
	case !project.Valid:
		respondError(w, http.StatusUnprocessableEntity, "a issue precisa estar em um projeto para achar o contato do cliente")
		return
	}
	block, err := ParsePostBlock(description)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if _, ok := a.syncArt(ctx, w, ws, user, issue); !ok {
		return
	}
	content, err := buildContent(ctx, a.DB, ws, issue, block)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read the media")
		return
	}
	if len(content.Media) == 0 {
		respondError(w, http.StatusUnprocessableEntity, "anexe a arte ou o vídeo na issue antes de enviar para o cliente")
		return
	}

	name, phone, reason, err := approvalContact(ctx, a.DB, ws, project, contact)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load contacts")
		return
	}
	if reason != "" {
		respondError(w, http.StatusUnprocessableEntity, reason)
		return
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to create the link")
		return
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	// One statement, so there is never a moment with two live links or none.
	created, err := scanClientApproval(a.DB.QueryRow(ctx, `
		WITH voided AS (
			UPDATE ext_client_approval SET status = 'cancelled'
			WHERE workspace_id = $1 AND issue_id = $2 AND status = 'pending'
		)
		INSERT INTO ext_client_approval (workspace_id, issue_id, project_id, contact_name, contact_phone, token_hash, content_hash, expires_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+clientApprovalColumns,
		ws, issue, project, name, phone, tokenHash(token), content.hash(), time.Now().Add(clientApprovalTTL), user))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save the link")
		return
	}
	created.Path = "/api/ext-approval/" + token
	created.Current = true
	if in.Send {
		a.sendClientApproval(ctx, &created)
	}
	respond(w, http.StatusCreated, created)
}

// approvalContact is the person of the project who approves, or why there is
// none, in pt-BR.
func approvalContact(ctx context.Context, q db.DBTX, ws, project, contact pgtype.UUID) (name, phone, reason string, err error) {
	rows, err := q.Query(ctx, `SELECT COALESCE(resource_ref->>'name', ''), COALESCE(resource_ref->>'phone', '')
		FROM project_resource
		WHERE workspace_id = $1 AND project_id = $2 AND resource_type = 'contact' AND ($3::uuid IS NULL OR id = $3)
		LIMIT 2`, ws, project, contact)
	if err != nil {
		return "", "", "", err
	}
	type person struct{ Name, Phone string }
	people, err := pgx.CollectRows(rows, pgx.RowToStructByPos[person])
	switch {
	case err != nil:
		return "", "", "", err
	case len(people) == 0:
		return "", "", "cadastre o contato do cliente no projeto", nil
	case len(people) > 1:
		return "", "", "o projeto tem mais de um contato: deixe só o de quem aprova", nil
	}
	return people[0].Name, people[0].Phone, "", nil
}

// sendClientApproval delivers a new link and records the outcome. The link
// stays valid on failure, so the team can still send it by hand.
func (a *API) sendClientApproval(ctx context.Context, c *ClientApproval) {
	// Finish even if the browser goes away, so the record matches what happened.
	ctx = context.WithoutCancel(ctx)
	err := a.Hermes.Send(ctx, "approval-"+c.ID, c.ContactPhone, approvalMessage(c.ContactName, a.Hermes.PublicURL+c.Path))
	if err != nil {
		c.SendError = err.Error()
	} else {
		now := time.Now()
		c.SentAt = &now
	}
	if _, err := a.DB.Exec(ctx, `UPDATE ext_client_approval SET sent_at = $2, send_error = $3 WHERE id = $1`, c.ID, c.SentAt, c.SendError); err != nil {
		slog.Error("client approval: could not record the send", "approval_id", c.ID, "error", err)
	}
}

// listClientApprovals returns the links of one issue, newest first.
func (a *API) listClientApprovals(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	issue, err := util.ParseUUID(r.URL.Query().Get("issue_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid issue_id")
		return
	}
	rows, err := a.DB.Query(r.Context(), `SELECT `+clientApprovalColumns+` FROM ext_client_approval
		WHERE workspace_id = $1 AND issue_id = $2 ORDER BY created_at DESC, id LIMIT 50`, ws, issue)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list approvals")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ClientApproval, error) { return scanClientApproval(row) })
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read approvals")
		return
	}
	if out == nil {
		out = []ClientApproval{}
	}
	if len(out) > 0 {
		current, err := currentContentHash(r.Context(), a.DB, ws, issue)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "failed to read the post")
			return
		}
		for i := range out {
			out[i].Current = out[i].contentHash == current
		}
	}
	respond(w, http.StatusOK, out)
}

// cancelClientApproval voids a link. Cancelling an approval also withdraws it
// for posts not queued yet.
func (a *API) cancelClientApproval(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := a.DB.Exec(r.Context(), `UPDATE ext_client_approval SET status = 'cancelled' WHERE id = $1 AND workspace_id = $2`, id, ws)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to cancel")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "approval not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
