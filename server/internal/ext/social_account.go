// The Meta token a workspace may keep so that importing new Pages does not need
// it pasted again. It reaches every Page its owner manages, so it is stored only
// on request, sealed, never sent back, and can be forgotten at any time.
package ext

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// savedAccount is what the UI learns about the kept token: never the token.
type savedAccount struct {
	Saved bool `json:"saved"`
	// ExpiresAt is empty when Meta gave no expiry.
	ExpiresAt string `json:"expires_at"`
}

func (a *API) socialAccountStatus(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var expires pgtype.Timestamptz
	err := a.DB.QueryRow(r.Context(), `SELECT expires_at FROM ext_social_account WHERE workspace_id = $1`, ws).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusOK, savedAccount{})
		return
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read the saved token")
		return
	}
	out := savedAccount{Saved: true}
	if expires.Valid {
		out.ExpiresAt = expires.Time.UTC().Format(time.RFC3339)
	}
	respond(w, http.StatusOK, out)
}

func (a *API) forgetSocialAccount(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_social_account WHERE workspace_id = $1`, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to forget the token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// savedToken opens the kept token; "" when there is none.
func (a *API) savedToken(ctx context.Context, ws pgtype.UUID) (string, error) {
	var sealed []byte
	err := a.DB.QueryRow(ctx, `SELECT token_enc FROM ext_social_account WHERE workspace_id = $1`, ws).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		return "", err
	}
	return box.Open(sealed)
}

// keepToken seals the token, replacing any kept before. A zero expiry is stored as NULL.
func (a *API) keepToken(ctx context.Context, ws, user pgtype.UUID, token string, expiresAt time.Time) error {
	box, err := SecretBoxFromEnv()
	if err != nil {
		return err
	}
	sealed, err := box.Seal(token)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `
		INSERT INTO ext_social_account (workspace_id, token_enc, expires_at, saved_by)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id) DO UPDATE
		SET token_enc = EXCLUDED.token_enc, expires_at = EXCLUDED.expires_at, saved_by = EXCLUDED.saved_by, updated_at = now()`,
		ws, sealed, pgtype.Timestamptz{Time: expiresAt, Valid: !expiresAt.IsZero()}, user)
	return err
}
