// Team API of the Figma integration: the workspace token and the "update from
// Figma" button of a post. Owner/admin only, like the rest of /api/ext.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

// mountFigma is called inside the client approval group.
func (a *API) mountFigma(r chi.Router) {
	r.Get("/figma/account", a.figmaAccountStatus)
	r.Put("/figma/account", a.saveFigmaAccount)
	r.Delete("/figma/account", a.forgetFigmaAccount)
	r.Post("/figma/sync", a.syncFigmaPost)
}

func (a *API) figmaAccountStatus(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var saved bool
	if err := a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM ext_figma_account WHERE workspace_id = $1)`, ws).Scan(&saved); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read the saved token")
		return
	}
	respond(w, http.StatusOK, map[string]bool{"saved": saved})
}

// saveFigmaAccount keeps the token sealed. It is not tried here: that would
// need a scope the export does not, and the first export reports a bad token.
func (a *API) saveFigmaAccount(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil || strings.TrimSpace(in.Token) == "" {
		respondError(w, http.StatusBadRequest, "informe o token do Figma")
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	sealed, err := box.Seal(strings.TrimSpace(in.Token))
	if err == nil {
		_, err = a.DB.Exec(r.Context(), `
			INSERT INTO ext_figma_account (workspace_id, token_enc, saved_by) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id) DO UPDATE
			SET token_enc = EXCLUDED.token_enc, saved_by = EXCLUDED.saved_by, updated_at = now()`, ws, sealed, user)
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save the token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) forgetFigmaAccount(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_figma_account WHERE workspace_id = $1`, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to forget the token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// syncArt refreshes the art of the posts before a link for them is made. It
// answers the request and returns false when it cannot: the client must not get
// a version the team believes was replaced.
func (a *API) syncArt(ctx context.Context, w http.ResponseWriter, ws, user pgtype.UUID, issues ...pgtype.UUID) ([]ArtResult, bool) {
	if a.Art == nil {
		return nil, true
	}
	// Finish even if the browser goes away, so a delivery is never cut in half.
	results, err := a.Art.Sync(context.WithoutCancel(ctx), ws, user, issues)
	if msg := userMessage(err); msg != "" {
		slog.Warn("figma: sync refused", "reason", msg)
		respondError(w, http.StatusUnprocessableEntity, msg)
		return nil, false
	}
	if err != nil {
		slog.Error("figma: sync failed", "error", err)
		respondError(w, http.StatusInternalServerError, "não foi possível atualizar a arte pelo Figma")
		return nil, false
	}
	return results, true
}

// syncFigmaPost is the "update from Figma" button.
func (a *API) syncFigmaPost(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		IssueID string `json:"issue_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	issue, err := util.ParseUUID(in.IssueID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid issue_id")
		return
	}
	if a.Art == nil {
		respondError(w, http.StatusUnprocessableEntity, "o armazenamento de arquivos não está configurado")
		return
	}
	var status string
	err = a.DB.QueryRow(r.Context(), `SELECT status FROM issue WHERE id = $1 AND workspace_id = $2`, issue, ws).Scan(&status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "issue not found")
		return
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to load issue")
		return
	case status == "cancelled":
		respondError(w, http.StatusUnprocessableEntity, "a issue está cancelada")
		return
	}
	results, ok := a.syncArt(r.Context(), w, ws, user, issue)
	if !ok {
		return
	}
	if results[0].Skipped != "" {
		respondError(w, http.StatusUnprocessableEntity, results[0].Skipped)
		return
	}
	// A queued post keeps the media it was queued with.
	var scheduled bool
	if err := a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM ext_social_post
		WHERE workspace_id = $1 AND issue_id = $2 AND status <> 'failed')`, ws, issue).Scan(&scheduled); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read the queue")
		return
	}
	respond(w, http.StatusOK, map[string]any{"frames": results[0].Frames, "changed": results[0].Changed, "scheduled": scheduled})
}
