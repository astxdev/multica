// HTTP API for social connections (Facebook Page + Instagram account) and for
// the queue of posts. Routes sit under /api/ext behind the owner/admin and
// human-actor guards. The access token is only accepted here, sealed at rest
// and never sent back.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

func (a *API) mountSocial(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagFlows))
		r.Get("/social/connections", a.listConnections)
		r.Post("/social/connections", a.createConnection)
		r.Put("/social/connections/{id}", a.updateConnection)
		r.Delete("/social/connections/{id}", a.deleteConnection)
		r.Post("/social/connections/{id}/test", a.testConnection)
		r.Post("/social/pages", a.listImportablePages)
		r.Post("/social/import", a.importPages)
		r.Get("/social/account", a.socialAccountStatus)
		r.Delete("/social/account", a.forgetSocialAccount)
		r.Get("/social/posts", a.listSocialPosts)
		r.Post("/social/posts/{id}/retry", a.retrySocialPost)
	})
}

// SocialConnection is a connection as the UI sees it: no token.
type SocialConnection struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	PageID       string    `json:"page_id"`
	PageName     string    `json:"page_name"`
	IGUserID     string    `json:"ig_user_id"`
	HasInstagram bool      `json:"has_instagram"`
	CreatedAt    time.Time `json:"created_at"`
	// ProjectID ties the connection to one client; empty means any.
	ProjectID string `json:"project_id"`
}

// SocialPostRow is one queued, scheduled or finished post.
type SocialPostRow struct {
	ID            string    `json:"id"`
	Platform      string    `json:"platform"`
	Status        string    `json:"status"`
	Caption       string    `json:"caption"`
	ScheduledFor  time.Time `json:"scheduled_for"`
	Error         string    `json:"error"`
	ExternalID    string    `json:"external_id"`
	IssueID       string    `json:"issue_id"`
	IssueTitle    string    `json:"issue_title"`
	ConnectionID  string    `json:"connection_id"`
	Connection    string    `json:"connection"`
	AttemptsSoFar int       `json:"attempts"`
}

func (a *API) meta() *Meta {
	if a.Meta != nil {
		return a.Meta
	}
	return NewMeta()
}

const connectionSelect = `SELECT id::text, name, page_id, page_name, ig_user_id, created_at, COALESCE(project_id::text, '') FROM ext_social_connection`

func scanConnection(row pgx.Row) (SocialConnection, error) {
	var c SocialConnection
	if err := row.Scan(&c.ID, &c.Name, &c.PageID, &c.PageName, &c.IGUserID, &c.CreatedAt, &c.ProjectID); err != nil {
		return c, err
	}
	c.HasInstagram = c.IGUserID != ""
	return c, nil
}

func (a *API) listConnections(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), connectionSelect+` WHERE workspace_id = $1 ORDER BY name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list connections")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SocialConnection, error) { return scanConnection(row) })
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read connections")
		return
	}
	if out == nil {
		out = []SocialConnection{}
	}
	respond(w, http.StatusOK, out)
}

type connectionInput struct {
	Name   string `json:"name"`
	PageID string `json:"page_id"`
	Token  string `json:"token"`
	// ProjectID is left alone when absent; "" unties the connection.
	ProjectID *string `json:"project_id"`
}

// project validates the requested project. ok is false after an error answer.
func (a *API) connectionProject(w http.ResponseWriter, r *http.Request, ws pgtype.UUID, in *string) (project pgtype.UUID, ok bool) {
	if in == nil || *in == "" {
		return project, true
	}
	project, err := util.ParseUUID(*in)
	if err == nil {
		var found bool
		err = a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM project WHERE id = $1 AND workspace_id = $2)`, project, ws).Scan(&found)
		if err == nil && found {
			return project, true
		}
	}
	respondError(w, http.StatusBadRequest, "projeto inválido")
	return pgtype.UUID{}, false
}

// tieConnection stores the project chosen in the request, if one was sent.
func (a *API) tieConnection(ctx context.Context, ws pgtype.UUID, conn *SocialConnection, in *string, project pgtype.UUID) error {
	if in == nil {
		return nil
	}
	if _, err := a.DB.Exec(ctx, `UPDATE ext_social_connection SET project_id = $3 WHERE id = $1 AND workspace_id = $2`, conn.ID, ws, project); err != nil {
		return err
	}
	conn.ProjectID = *in
	return nil
}

// metaProblem turns a Graph error into an answer the person can act on.
func metaProblem(w http.ResponseWriter, err error) {
	var me *MetaError
	if errors.As(err, &me) && me.Code == 190 {
		respondError(w, http.StatusUnprocessableEntity, "a Meta recusou o token (expirou ou foi revogado). Gere um novo e cole de novo.")
		return
	}
	respondError(w, http.StatusUnprocessableEntity, "não foi possível validar na Meta: "+err.Error())
}

func (a *API) createConnection(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in connectionInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid body")
		return
	}
	in.Name, in.Token, in.PageID = strings.TrimSpace(in.Name), strings.TrimSpace(in.Token), strings.TrimSpace(in.PageID)
	if in.Name == "" || in.Token == "" {
		respondError(w, http.StatusBadRequest, "informe o nome e o token")
		return
	}
	project, ok := a.connectionProject(w, r, ws, in.ProjectID)
	if !ok {
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	info, err := a.meta().Inspect(r.Context(), in.Token, in.PageID)
	if err != nil {
		metaProblem(w, err)
		return
	}
	sealed, err := box.Seal(in.Token)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to seal token")
		return
	}
	conn, err := scanConnection(a.DB.QueryRow(r.Context(), `
		INSERT INTO ext_social_connection (workspace_id, name, page_id, page_name, ig_user_id, token_enc, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id::text, name, page_id, page_name, ig_user_id, created_at, COALESCE(project_id::text, '')`,
		ws, in.Name, info.PageID, info.PageName, info.IGUserID, sealed, user))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save connection")
		return
	}
	if err := a.tieConnection(r.Context(), ws, &conn, in.ProjectID, project); err != nil {
		respondError(w, http.StatusInternalServerError, "conexão salva, mas não foi possível ligar o projeto")
		return
	}
	respond(w, http.StatusCreated, conn)
}

// updateConnection renames a connection and, when a token is sent, replaces it
// (the usual case: the old token expired).
func (a *API) updateConnection(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in connectionInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid body")
		return
	}
	in.Name, in.Token = strings.TrimSpace(in.Name), strings.TrimSpace(in.Token)
	if in.Name == "" {
		respondError(w, http.StatusBadRequest, "informe o nome")
		return
	}
	var pageID string
	if err := a.DB.QueryRow(r.Context(), `SELECT page_id FROM ext_social_connection WHERE id = $1 AND workspace_id = $2`, id, ws).Scan(&pageID); err != nil {
		respondError(w, http.StatusNotFound, "connection not found")
		return
	}
	project, ok := a.connectionProject(w, r, ws, in.ProjectID)
	if !ok {
		return
	}
	if in.Token == "" {
		conn, err := scanConnection(a.DB.QueryRow(r.Context(), `
			UPDATE ext_social_connection SET name = $3, updated_at = now() WHERE id = $1 AND workspace_id = $2
			RETURNING id::text, name, page_id, page_name, ig_user_id, created_at, COALESCE(project_id::text, '')`, id, ws, in.Name))
		if err != nil {
			respondError(w, http.StatusInternalServerError, "failed to save connection")
			return
		}
		if err := a.tieConnection(r.Context(), ws, &conn, in.ProjectID, project); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to save the project")
			return
		}
		respond(w, http.StatusOK, conn)
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	// The new token must reach the same Page, or posts would go to the wrong place.
	info, err := a.meta().Inspect(r.Context(), in.Token, pageID)
	if err != nil {
		metaProblem(w, err)
		return
	}
	sealed, err := box.Seal(in.Token)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to seal token")
		return
	}
	conn, err := scanConnection(a.DB.QueryRow(r.Context(), `
		UPDATE ext_social_connection SET name = $3, token_enc = $4, page_name = $5, ig_user_id = $6, updated_at = now()
		WHERE id = $1 AND workspace_id = $2
		RETURNING id::text, name, page_id, page_name, ig_user_id, created_at, COALESCE(project_id::text, '')`, id, ws, in.Name, sealed, info.PageName, info.IGUserID))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save connection")
		return
	}
	// A token swap is the fix for posts that failed on an expired token, so give them another go.
	_, _ = a.DB.Exec(r.Context(), `UPDATE ext_social_post SET status = 'queued', attempts = 0, next_attempt_at = now(), updated_at = now() WHERE connection_id = $1 AND workspace_id = $2 AND status = 'failed' AND error LIKE '%token%'`, id, ws)
	if err := a.tieConnection(r.Context(), ws, &conn, in.ProjectID, project); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save the project")
		return
	}
	respond(w, http.StatusOK, conn)
}

func (a *API) deleteConnection(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var pending int
	if err := a.DB.QueryRow(r.Context(), `SELECT count(*) FROM ext_social_post WHERE connection_id = $1 AND workspace_id = $2 AND status = 'queued'`, id, ws).Scan(&pending); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to check posts")
		return
	}
	if pending > 0 {
		respondError(w, http.StatusConflict, "há "+strconv.Itoa(pending)+" post(s) na fila desta conexão: espere publicar ou cancele antes de remover")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_social_connection WHERE id = $1 AND workspace_id = $2`, id, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete connection")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testConnection checks the stored token against Meta and refreshes the Page and
// Instagram details, so a person sees right away whether the token still works.
func (a *API) testConnection(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var sealed []byte
	var pageID string
	if err := a.DB.QueryRow(r.Context(), `SELECT token_enc, page_id FROM ext_social_connection WHERE id = $1 AND workspace_id = $2`, id, ws).Scan(&sealed, &pageID); err != nil {
		respondError(w, http.StatusNotFound, "connection not found")
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	token, err := box.Open(sealed)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	info, err := a.meta().Inspect(r.Context(), token, pageID)
	if err != nil {
		metaProblem(w, err)
		return
	}
	conn, err := scanConnection(a.DB.QueryRow(r.Context(), `
		UPDATE ext_social_connection SET page_name = $3, ig_user_id = $4, updated_at = now() WHERE id = $1 AND workspace_id = $2
		RETURNING id::text, name, page_id, page_name, ig_user_id, created_at, COALESCE(project_id::text, '')`, id, ws, info.PageName, info.IGUserID))
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save connection")
		return
	}
	respond(w, http.StatusOK, conn)
}

func (a *API) listSocialPosts(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT p.id::text, p.platform, p.status, p.caption, p.scheduled_for, p.error, p.external_id,
		       p.issue_id::text, COALESCE(i.title, ''), p.connection_id::text, COALESCE(c.name, ''), p.attempts
		FROM ext_social_post p
		LEFT JOIN issue i ON i.id = p.issue_id
		LEFT JOIN ext_social_connection c ON c.id = p.connection_id
		WHERE p.workspace_id = $1
		ORDER BY p.scheduled_for DESC, p.id LIMIT 200`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list posts")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SocialPostRow, error) {
		var p SocialPostRow
		err := row.Scan(&p.ID, &p.Platform, &p.Status, &p.Caption, &p.ScheduledFor, &p.Error, &p.ExternalID, &p.IssueID, &p.IssueTitle, &p.ConnectionID, &p.Connection, &p.AttemptsSoFar)
		return p, err
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read posts")
		return
	}
	if out == nil {
		out = []SocialPostRow{}
	}
	respond(w, http.StatusOK, out)
}

// retrySocialPost puts a failed post back in the queue.
func (a *API) retrySocialPost(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_social_post SET status = 'queued', attempts = 0, error = '', next_attempt_at = now(), updated_at = now()
		WHERE id = $1 AND workspace_id = $2 AND status = 'failed'`, id, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to retry post")
		return
	}
	if tag.RowsAffected() == 0 {
		respondError(w, http.StatusConflict, "só posts que falharam podem ser tentados de novo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
