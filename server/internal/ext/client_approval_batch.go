// One approval link for several posts of the same client. Each post keeps its
// own row, so the decision, the content hash and the publishing gate work as
// with a single link; the rows only share batch_hash, the hash of the token.
package ext

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// maxBatchPosts keeps the client's page and one request bounded.
const maxBatchPosts = 30

// externalReview is the status of a post waiting for the client.
const externalReview = "in_review"

// ApprovalCandidate is a post in external review of the same project.
type ApprovalCandidate struct {
	IssueID string `json:"issue_id"`
	Title   string `json:"title"`
	// Reason says why the post cannot be sent yet; empty when it can.
	Reason string `json:"reason"`
	// Waiting is true when a link for it is still unanswered.
	Waiting bool `json:"waiting"`
}

// postReadiness returns the content of a post, or why it cannot be sent, in
// pt-BR. err is only for failures of the database.
func postReadiness(ctx context.Context, q db.DBTX, ws, issue pgtype.UUID, description string) (content postContent, reason string, err error) {
	block, perr := ParsePostBlock(description)
	if perr != nil {
		return content, perr.Error(), nil
	}
	content, err = buildContent(ctx, q, ws, issue, block)
	if err != nil {
		return content, "", err
	}
	if len(content.Media) == 0 {
		return content, "anexe a arte ou o vídeo na issue antes de enviar para o cliente", nil
	}
	return content, "", nil
}

// listApprovalCandidates returns the posts in external review of the project of
// an issue.
func (a *API) listApprovalCandidates(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	issue, err := util.ParseUUID(r.URL.Query().Get("issue_id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid issue_id")
		return
	}
	ctx := r.Context()
	rows, err := a.DB.Query(ctx, `
		SELECT i.id, i.title, COALESCE(i.description, ''),
		  EXISTS (SELECT 1 FROM ext_client_approval c WHERE c.workspace_id = i.workspace_id AND c.issue_id = i.id
		    AND c.status = 'pending' AND c.expires_at > now())
		FROM issue i
		WHERE i.workspace_id = $1 AND i.status = $3
		  AND i.project_id = (SELECT project_id FROM issue WHERE id = $2 AND workspace_id = $1)
		ORDER BY i.created_at, i.id LIMIT 100`, ws, issue, externalReview)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list posts")
		return
	}
	type row struct {
		ID                 pgtype.UUID
		Title, Description string
		Waiting            bool
	}
	posts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read posts")
		return
	}
	out := []ApprovalCandidate{}
	for _, p := range posts {
		_, reason, err := postReadiness(ctx, a.DB, ws, p.ID, p.Description)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "failed to read posts")
			return
		}
		out = append(out, ApprovalCandidate{IssueID: util.UUIDToString(p.ID), Title: p.Title, Reason: reason, Waiting: p.Waiting})
	}
	respond(w, http.StatusOK, out)
}

// ApprovalBatch is a new link for several posts. Path is shown only once.
type ApprovalBatch struct {
	Path         string     `json:"path"`
	Count        int        `json:"count"`
	ContactName  string     `json:"contact_name"`
	ContactPhone string     `json:"contact_phone"`
	SentAt       *time.Time `json:"sent_at"`
	SendError    string     `json:"send_error"`
}

// createApprovalBatch makes one link for several posts of one project and voids
// the links those posts were still waiting on.
func (a *API) createApprovalBatch(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		IssueIDs []string `json:"issue_ids"`
		Send     bool     `json:"send"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(in.IssueIDs) == 0 || len(in.IssueIDs) > maxBatchPosts {
		respondError(w, http.StatusBadRequest, "escolha de 1 a "+strconv.Itoa(maxBatchPosts)+" posts")
		return
	}
	if in.Send && a.Hermes == nil {
		respondError(w, http.StatusUnprocessableEntity, "o envio pelo WhatsApp não está configurado")
		return
	}
	ctx := r.Context()
	var posts []linkPost
	var descriptions []string
	var titles []string
	var project pgtype.UUID
	seen := map[pgtype.UUID]bool{}
	for _, id := range in.IssueIDs {
		issue, err := util.ParseUUID(id)
		if err != nil {
			respondError(w, http.StatusBadRequest, "invalid issue_id")
			return
		}
		if seen[issue] {
			continue
		}
		seen[issue] = true
		var title, status, description string
		var own pgtype.UUID
		err = a.DB.QueryRow(ctx, `SELECT title, status, COALESCE(description, ''), project_id FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).
			Scan(&title, &status, &description, &own)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			respondError(w, http.StatusNotFound, "issue not found")
			return
		case err != nil:
			respondError(w, http.StatusInternalServerError, "failed to load issue")
			return
		case status != externalReview:
			respondError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%q precisa estar em revisão externa para ir ao cliente", title))
			return
		case !own.Valid:
			respondError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%q precisa estar em um projeto", title))
			return
		case project.Valid && own != project:
			respondError(w, http.StatusUnprocessableEntity, "os posts precisam ser do mesmo projeto")
			return
		}
		project = own
		posts = append(posts, linkPost{issue: issue})
		titles = append(titles, title)
		descriptions = append(descriptions, description)
	}

	issues := make([]pgtype.UUID, len(posts))
	for i, p := range posts {
		issues[i] = p.issue
	}
	if _, ok := a.syncArt(ctx, w, ws, user, issues...); !ok {
		return
	}
	for i, p := range posts {
		content, reason, err := postReadiness(ctx, a.DB, ws, p.issue, descriptions[i])
		if err != nil {
			respondError(w, http.StatusInternalServerError, "failed to read the post")
			return
		}
		if reason != "" {
			respondError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%q: %s", titles[i], reason))
			return
		}
		posts[i].hash = content.hash()
	}

	name, phone, reason, err := approvalContact(ctx, a.DB, ws, project, pgtype.UUID{})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load contacts")
		return
	}
	if reason != "" {
		respondError(w, http.StatusUnprocessableEntity, reason)
		return
	}

	token, err := insertBatchLink(ctx, a.DB, batchLink{ws: ws, project: project, user: user, name: name, phone: phone, posts: posts})
	if err != nil {
		slog.Error("client approval: batch failed", "error", err)
		respondError(w, http.StatusInternalServerError, "failed to save the link")
		return
	}
	out := ApprovalBatch{Path: "/api/ext-approval/" + token, Count: len(posts), ContactName: name, ContactPhone: phone}
	if in.Send {
		deliverBatch(ctx, a.DB, a.Hermes, &out, tokenHash(token))
	}
	respond(w, http.StatusCreated, out)
}

// linkPost is one post of a link and the content the client will see.
type linkPost struct {
	issue pgtype.UUID
	hash  string
}

// batchLink is a new link to be stored.
type batchLink struct {
	ws, project, user pgtype.UUID
	name, phone       string
	// sendError marks the rows before the message leaves, when it matters that
	// an interrupted send is not mistaken for a delivered one.
	sendError string
	posts     []linkPost
}

// insertBatchLink stores one link for the posts, voiding the ones they were
// still waiting on, and returns its token.
func insertBatchLink(ctx context.Context, q db.DBTX, l batchLink) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	issues := make([]pgtype.UUID, len(l.posts))
	hashes := make([]string, len(l.posts))
	tokens := make([]string, len(l.posts))
	for i, p := range l.posts {
		// token_hash is unique per row; the link is found by batch_hash.
		issues[i], hashes[i], tokens[i] = p.issue, p.hash, tokenHash(token+":"+strconv.Itoa(i+1))
	}
	// One statement, so there is never a moment with two live links or none. The
	// microsecond steps keep the posts on the page in the order chosen.
	_, err := q.Exec(ctx, `
		WITH voided AS (
			UPDATE ext_client_approval SET status = 'cancelled'
			WHERE workspace_id = $1 AND issue_id = ANY($2) AND status = 'pending'
		)
		INSERT INTO ext_client_approval (workspace_id, issue_id, project_id, contact_name, contact_phone, token_hash, batch_hash, content_hash, expires_at, created_by, created_at, send_error)
		SELECT $1, p.issue, $3, $4, $5, p.token, $6, p.content, $7, $8, now() + p.n * interval '1 microsecond', $11
		FROM unnest($2::uuid[], $9::text[], $10::text[]) WITH ORDINALITY AS p(issue, content, token, n)`,
		l.ws, issues, l.project, l.name, l.phone, tokenHash(token), time.Now().Add(clientApprovalTTL), l.user, hashes, tokens, l.sendError)
	return token, err
}

// deliverBatch sends the link and records the outcome on every row.
func deliverBatch(ctx context.Context, q db.DBTX, hermes *Hermes, b *ApprovalBatch, batch string) {
	ctx = context.WithoutCancel(ctx)
	err := hermes.Send(ctx, "batch-"+batch[:32], b.ContactPhone, batchMessage(b.ContactName, b.Count, hermes.PublicURL+b.Path))
	if err != nil {
		b.SendError = err.Error()
	} else {
		now := time.Now()
		b.SentAt = &now
	}
	if _, err := q.Exec(ctx, `UPDATE ext_client_approval SET sent_at = $2, send_error = $3 WHERE batch_hash = $1`, batch, b.SentAt, b.SendError); err != nil {
		slog.Error("client approval: could not record the send", "error", err)
	}
}

func batchMessage(name string, count int, link string) string {
	if count == 1 {
		return approvalMessage(name, link)
	}
	return fmt.Sprintf("%s Você tem %d posts para aprovar: %s\n\nPara aprovar ou pedir ajuste, use o link. Respostas por aqui não contam como aprovação.", greeting(name), count, link)
}
