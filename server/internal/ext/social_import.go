// Imports the Pages one Meta token reaches, so a person connects many clients at
// once instead of copying one Page token at a time. The pasted token is used for
// the request only: what is stored is each Page's own token, sealed.
package ext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	pagesPerRequest = 100
	maxPageRequests = 20
	maxImportItems  = 200
	// Page tokens inherit the life of the token they come from, so a token about
	// to die would leave every imported connection broken within hours.
	minImportTokenLife = 24 * time.Hour
)

// AccountPage is one Page a token reaches, with that Page's own token.
type AccountPage struct {
	PageInfo
	Token      string
	IGUsername string
	CanPublish bool
}

// Pages lists every Page the token reaches (GET me/accounts).
func (m *Meta) Pages(ctx context.Context, token string) ([]AccountPage, error) {
	var pages []AccountPage
	q := url.Values{
		"fields": {"id,name,access_token,tasks,instagram_business_account{id,username}"},
		"limit":  {fmt.Sprint(pagesPerRequest)},
	}
	for range maxPageRequests {
		var out struct {
			Data []struct {
				ID    string   `json:"id"`
				Name  string   `json:"name"`
				Token string   `json:"access_token"`
				Tasks []string `json:"tasks"`
				IG    *struct {
					ID       string `json:"id"`
					Username string `json:"username"`
				} `json:"instagram_business_account"`
			} `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := m.call(ctx, http.MethodGet, "me/accounts", token, q, nil, "", &out); err != nil {
			return nil, err
		}
		for _, p := range out.Data {
			page := AccountPage{
				PageInfo:   PageInfo{PageID: p.ID, PageName: p.Name},
				Token:      p.Token,
				CanPublish: len(p.Tasks) == 0 || slices.Contains(p.Tasks, "CREATE_CONTENT"),
			}
			if p.IG != nil {
				page.IGUserID, page.IGUsername = p.IG.ID, p.IG.Username
			}
			pages = append(pages, page)
		}
		// paging.next carries the token in its URL, so only the cursor is reused.
		if out.Paging.Next == "" || out.Paging.Cursors.After == "" {
			break
		}
		q.Set("after", out.Paging.Cursors.After)
	}
	return pages, nil
}

// TokenExpiry reports when a token dies; the zero time means never. known is
// false when Meta does not answer, which happens to people without a role on the app.
func (m *Meta) TokenExpiry(ctx context.Context, token string) (at time.Time, known bool) {
	var out struct {
		Data struct {
			ExpiresAt *int64 `json:"expires_at"`
		} `json:"data"`
	}
	// The error is dropped on purpose: it can quote the URL, which holds the token.
	if err := m.call(ctx, http.MethodGet, "debug_token", token, url.Values{"input_token": {token}}, nil, "", &out); err != nil || out.Data.ExpiresAt == nil {
		return time.Time{}, false
	}
	if *out.Data.ExpiresAt == 0 {
		return time.Time{}, true
	}
	return time.Unix(*out.Data.ExpiresAt, 0), true
}

type importInput struct {
	// Token is empty to use the one the workspace kept.
	Token string `json:"token"`
	// Remember keeps a pasted token for next time.
	Remember bool `json:"remember"`
	Items    []struct {
		PageID string `json:"page_id"`
		// ProjectID ties the connection to one client; "" leaves it for any.
		ProjectID string `json:"project_id"`
	} `json:"items"`
}

// ImportablePage is a Page as the import dialog sees it: no token.
type ImportablePage struct {
	PageID       string `json:"page_id"`
	PageName     string `json:"page_name"`
	IGUsername   string `json:"ig_username"`
	HasInstagram bool   `json:"has_instagram"`
	CanPublish   bool   `json:"can_publish"`
	Connected    bool   `json:"connected"`
	ProjectID    string `json:"project_id"`
}

// accountPages reads the request and the Pages its token reaches. ok is false
// after an error answer.
func (a *API) accountPages(w http.ResponseWriter, r *http.Request, ws pgtype.UUID) (in importInput, pages []AccountPage, ok bool) {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid body")
		return in, nil, false
	}
	in.Token = strings.TrimSpace(in.Token)
	pasted := in.Token != ""
	if !pasted {
		saved, err := a.savedToken(r.Context(), ws)
		if err != nil {
			respondError(w, http.StatusUnprocessableEntity, "não foi possível abrir o token salvo: cole o token de novo")
			return in, nil, false
		}
		if in.Token = saved; saved == "" {
			respondError(w, http.StatusBadRequest, "informe o token")
			return in, nil, false
		}
	}
	meta := a.meta()
	expiresAt, known := meta.TokenExpiry(r.Context(), in.Token)
	if known && !expiresAt.IsZero() && expiresAt.Sub(meta.now()) < minImportTokenLife {
		respondError(w, http.StatusUnprocessableEntity, "este token vale só por algumas horas e as conexões parariam junto. No Depurador de token da Meta, use “Estender token de acesso” e cole o token novo.")
		return in, nil, false
	}
	pages, err := meta.Pages(r.Context(), in.Token)
	if err != nil {
		metaProblem(w, err)
		return in, nil, false
	}
	// Only a token Meta just accepted is worth keeping.
	if pasted && in.Remember {
		user, ok := userID(w, r)
		if !ok {
			return in, nil, false
		}
		if err := a.keepToken(r.Context(), ws, user, in.Token, expiresAt); err != nil {
			respondError(w, http.StatusServiceUnavailable, "não foi possível salvar o token: "+err.Error())
			return in, nil, false
		}
	}
	return in, pages, true
}

// listImportablePages shows what a token reaches, before anything is saved.
func (a *API) listImportablePages(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	_, pages, ok := a.accountPages(w, r, ws)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `SELECT page_id, COALESCE(project_id::text, '') FROM ext_social_connection WHERE workspace_id = $1`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list connections")
		return
	}
	connected := map[string]string{}
	var pageID, projectID string
	if _, err := pgx.ForEachRow(rows, []any{&pageID, &projectID}, func() error {
		connected[pageID] = projectID
		return nil
	}); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read connections")
		return
	}
	out := make([]ImportablePage, 0, len(pages))
	for _, p := range pages {
		project, known := connected[p.PageID]
		out = append(out, ImportablePage{
			PageID: p.PageID, PageName: p.PageName, IGUsername: p.IGUsername,
			HasInstagram: p.IGUserID != "", CanPublish: p.CanPublish, Connected: known, ProjectID: project,
		})
	}
	slices.SortFunc(out, func(x, y ImportablePage) int {
		return strings.Compare(strings.ToLower(x.PageName), strings.ToLower(y.PageName))
	})
	respond(w, http.StatusOK, map[string]any{"pages": out})
}

type plannedImport struct {
	page    AccountPage
	project pgtype.UUID
	sealed  []byte
}

// importPages saves one connection per chosen Page. A Page already connected
// gets the new token instead of a second connection.
func (a *API) importPages(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	in, pages, ok := a.accountPages(w, r, ws)
	if !ok {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxImportItems {
		respondError(w, http.StatusBadRequest, "escolha ao menos uma Página")
		return
	}
	// Everything is checked before the first write: the import is all or nothing.
	planned := make([]plannedImport, 0, len(in.Items))
	for _, item := range in.Items {
		index := slices.IndexFunc(pages, func(p AccountPage) bool { return p.PageID == item.PageID })
		if index < 0 || pages[index].Token == "" || !pages[index].CanPublish {
			respondError(w, http.StatusUnprocessableEntity, "uma das Páginas escolhidas não permite publicar com este token: busque a lista de novo")
			return
		}
		project, ok := a.connectionProject(w, r, ws, &item.ProjectID)
		if !ok {
			return
		}
		sealed, err := box.Seal(pages[index].Token)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "failed to seal token")
			return
		}
		planned = append(planned, plannedImport{page: pages[index], project: project, sealed: sealed})
	}
	created, updated, err := a.saveImport(r.Context(), ws, user, planned)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save connections")
		return
	}
	respond(w, http.StatusOK, map[string]any{"created": created, "updated": updated})
}

func (a *API) saveImport(ctx context.Context, ws, user pgtype.UUID, planned []plannedImport) (created, updated int, err error) {
	// DBTX has no Begin; the server always passes the pool, which does.
	pool, ok := a.DB.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return 0, 0, errors.New("database does not support transactions")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if rerr := tx.Rollback(ctx); rerr != nil && !errors.Is(rerr, pgx.ErrTxClosed) && err == nil {
			err = rerr
		}
	}()
	for _, p := range planned {
		rows, err := tx.Query(ctx, `
			UPDATE ext_social_connection SET token_enc = $3, page_name = $4, ig_user_id = $5, project_id = $6, updated_at = now()
			WHERE workspace_id = $1 AND page_id = $2 RETURNING id`,
			ws, p.page.PageID, p.sealed, p.page.PageName, p.page.IGUserID, p.project)
		if err != nil {
			return 0, 0, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
		if err != nil {
			return 0, 0, err
		}
		if len(ids) == 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO ext_social_connection (workspace_id, name, page_id, page_name, ig_user_id, token_enc, created_by, project_id)
				VALUES ($1, $2, $3, $2, $4, $5, $6, $7)`,
				ws, p.page.PageName, p.page.PageID, p.page.IGUserID, p.sealed, user, p.project); err != nil {
				return 0, 0, fmt.Errorf("insert connection for page %s: %w", p.page.PageID, err)
			}
			created++
			continue
		}
		updated++
		// A new token is the fix for posts that failed on the old one.
		if _, err := tx.Exec(ctx, `
			UPDATE ext_social_post SET status = 'queued', attempts = 0, next_attempt_at = now(), updated_at = now()
			WHERE workspace_id = $1 AND connection_id = ANY($2) AND status = 'failed' AND error LIKE '%token%'`, ws, ids); err != nil {
			return 0, 0, err
		}
	}
	return created, updated, tx.Commit(ctx)
}
