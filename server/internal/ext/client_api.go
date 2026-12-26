// HTTP API of the client records for the team: owner/admin, humans only.
// Agents read the same data through client_agent_api.go with a per-client key.
package ext

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext/client"
	"github.com/multica-ai/multica/server/internal/util"
)

// FileStore is the slice of the server's object storage the client files need.
type FileStore interface {
	Upload(ctx context.Context, key string, data []byte, contentType string, filename string) (string, error)
	GetReader(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string)
}

func (a *API) mountClients(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagClients))
		r.Get("/clients", a.listClients)
		r.Post("/clients", a.saveClient)
		r.Get("/clients/{id}", a.getClient)
		r.Put("/clients/{id}", a.saveClient)
		r.Delete("/clients/{id}", a.deleteClient)
		r.Post("/clients/{id}/key", a.issueClientKey)
		r.Delete("/clients/{id}/key", a.revokeClientKey)
		r.Post("/clients/{id}/folders", a.addClientFolder)
		r.Delete("/clients/{id}/folders/{child}", a.deleteClientFolder)
		r.Post("/clients/{id}/files", a.addClientFile)
		r.Delete("/clients/{id}/files/{child}", a.deleteClientFile)
		r.Put("/clients/{id}/catalog", a.putCatalogItem)
		r.Delete("/clients/{id}/catalog/{child}", a.deleteCatalogItem)
	})
}

// clientInput is the body of a create or replace.
type clientInput struct {
	ProjectID string `json:"project_id"`
	client.Profile
}

func decodeBody(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<17)).Decode(into); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// valid reports a domain validation failure to the caller.
func valid(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	respondError(w, http.StatusBadRequest, err.Error())
	return false
}

// ownClient resolves {id} to a client of the caller's workspace.
func (a *API) ownClient(w http.ResponseWriter, r *http.Request) (pgtype.UUID, ClientRecord, bool) {
	ws, ok := scope(w, r)
	if !ok {
		return ws, ClientRecord{}, false
	}
	id, ok := pathID(w, r)
	if !ok {
		return ws, ClientRecord{}, false
	}
	c, err := a.client(r.Context(), ws, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "cliente não encontrado")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to load client")
	default:
		return ws, c, true
	}
	return ws, c, false
}

func (a *API) listClients(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), clientSelect+` WHERE workspace_id = $1 ORDER BY name`, ws)
	if err == nil {
		var out []ClientRecord
		if out, err = collect(rows, func(row pgx.CollectableRow) (ClientRecord, error) { return scanClient(row) }); err == nil {
			respond(w, http.StatusOK, out)
			return
		}
	}
	respondError(w, http.StatusInternalServerError, "failed to list clients")
}

func (a *API) getClient(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	detail := ClientDetail{ClientRecord: c}
	var err, ferr, cerr error
	detail.Folders, err = a.clientFolders(r.Context(), ws, c.ID)
	detail.Files, ferr = a.clientFiles(r.Context(), ws, c.ID)
	detail.Catalog, cerr = a.clientCatalog(r.Context(), ws, c.ID)
	if errors.Join(err, ferr, cerr) != nil {
		respondError(w, http.StatusInternalServerError, "failed to load client")
		return
	}
	respond(w, http.StatusOK, detail)
}

// saveClient creates (POST) or replaces (PUT) a record.
func (a *API) saveClient(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var in clientInput
	if !decodeBody(w, r, &in) || !valid(w, in.Profile.Normalize()) {
		return
	}
	var project pgtype.UUID
	if in.ProjectID != "" {
		var found bool
		var err error
		if project, err = util.ParseUUID(in.ProjectID); err == nil {
			err = a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM project WHERE id = $1 AND workspace_id = $2)`, project, ws).Scan(&found)
		}
		if err != nil || !found {
			respondError(w, http.StatusBadRequest, "projeto inválido")
			return
		}
	}
	brand, err := json.Marshal(in.Brand)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save client")
		return
	}
	args := []any{ws, project, in.Name, in.Document, in.Services, brand, in.CatalogStyle}
	status := http.StatusCreated
	query := `INSERT INTO ext_client (workspace_id, project_id, name, document, services, brand, catalog_style) VALUES ($1, $2, $3, $4, $5, $6, $7)`
	if r.Method == http.MethodPut {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		status, args = http.StatusOK, append(args, id)
		query = `UPDATE ext_client SET project_id = $2, name = $3, document = $4, services = $5, brand = $6, catalog_style = $7, updated_at = now()
			WHERE workspace_id = $1 AND id = $8`
	}
	c, err := scanClient(a.DB.QueryRow(r.Context(), query+
		` RETURNING id::text, COALESCE(project_id::text, ''), key_hash IS NOT NULL, name, document, services, brand, catalog_style`, args...))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "cliente não encontrado")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save client")
	default:
		respond(w, status, c)
	}
}

func (a *API) deleteClient(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	files, err := a.clientFiles(r.Context(), ws, c.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete client")
		return
	}
	catalog, err := a.clientCatalog(r.Context(), ws, c.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete client")
		return
	}
	// The record goes first: its key stops working even if the cleanup fails.
	for _, q := range []string{
		`DELETE FROM ext_client WHERE workspace_id = $1 AND id = $2`,
		`DELETE FROM ext_client_media_folder WHERE workspace_id = $1 AND client_id = $2`,
		`DELETE FROM ext_client_file WHERE workspace_id = $1 AND client_id = $2`,
		`DELETE FROM ext_catalog_item WHERE workspace_id = $1 AND client_id = $2`,
	} {
		if _, err := a.DB.Exec(r.Context(), q, ws, c.ID); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to delete client")
			return
		}
	}
	if a.Files != nil {
		for _, f := range files {
			a.Files.Delete(r.Context(), f.storageKey)
		}
		for _, i := range catalog {
			if i.previewKey != "" {
				a.Files.Delete(r.Context(), i.previewKey)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// clientKeyHash is what the database keeps of a client key.
func clientKeyHash(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// issueClientKey creates or replaces the agents' key; it is shown only here.
func (a *API) issueClientKey(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to create key")
		return
	}
	key := "mcli_" + base64.RawURLEncoding.EncodeToString(raw)
	if _, err := a.DB.Exec(r.Context(), `UPDATE ext_client SET key_hash = $3 WHERE workspace_id = $1 AND id = $2`, ws, c.ID, clientKeyHash(key)); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save key")
		return
	}
	base := strings.TrimRight(os.Getenv("MULTICA_PUBLIC_URL"), "/")
	w.Header().Set("Cache-Control", "no-store")
	// The path ends in /brand-assets because the agents' tools derive the other
	// addresses from that suffix, as they did on the ASTX platform.
	respond(w, http.StatusCreated, map[string]string{"key": key, "brand_url": base + "/api/ext-brand/brand-assets"})
}

func (a *API) revokeClientKey(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `UPDATE ext_client SET key_hash = NULL WHERE workspace_id = $1 AND id = $2`, ws, c.ID); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to revoke key")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) addClientFolder(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	var f client.MediaFolder
	if !decodeBody(w, r, &f) || !valid(w, f.Normalize()) {
		return
	}
	var count int
	if err := a.DB.QueryRow(r.Context(), `SELECT count(*) FROM ext_client_media_folder WHERE workspace_id = $1 AND client_id = $2 AND kind = $3`, ws, c.ID, f.Kind).Scan(&count); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save folder")
		return
	}
	if count >= client.MaxFoldersPerKind {
		respondError(w, http.StatusConflict, "limite de pastas deste tipo atingido")
		return
	}
	err := a.DB.QueryRow(r.Context(), `INSERT INTO ext_client_media_folder (workspace_id, client_id, kind, drive_folder_id, label)
		VALUES ($1, $2, $3, $4, $5) RETURNING id::text`, ws, c.ID, f.Kind, f.DriveFolderID, f.Label).Scan(&f.ID)
	switch {
	case uniqueViolation(err):
		respondError(w, http.StatusConflict, "esta pasta já está cadastrada")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save folder")
	default:
		respond(w, http.StatusCreated, f)
	}
}

func (a *API) deleteClientFolder(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	id, err := util.ParseUUID(chi.URLParam(r, "child"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_client_media_folder WHERE workspace_id = $1 AND client_id = $2 AND id = $3`, ws, c.ID, id); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete folder")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addClientFile takes a multipart upload: "file" plus the metadata fields.
func (a *API) addClientFile(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	if a.Files == nil {
		respondError(w, http.StatusServiceUnavailable, "armazenamento não configurado")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, client.MaxFileBytes+1<<20)
	upload, header, err := r.FormFile("file")
	if err != nil {
		respondError(w, http.StatusBadRequest, "envie um arquivo de até 25 MB")
		return
	}
	defer upload.Close()
	data, err := io.ReadAll(upload)
	if err != nil || len(data) == 0 || len(data) > client.MaxFileBytes {
		respondError(w, http.StatusBadRequest, "envie um arquivo de até 25 MB")
		return
	}
	weight, _ := strconv.Atoi(r.FormValue("font_weight"))
	meta := client.File{
		Category: r.FormValue("category"), Variant: r.FormValue("variant"), Name: header.Filename,
		FontFamily: r.FormValue("font_family"), FontWeight: weight, FontItalic: r.FormValue("font_italic") == "true",
	}
	if !valid(w, meta.Normalize()) {
		return
	}
	// The browser's type is not trusted; downloads are always attachments.
	mimeType := http.DetectContentType(data)
	if strings.HasSuffix(strings.ToLower(meta.Name), ".svg") {
		mimeType = "image/svg+xml"
	}
	f := ClientFile{MimeType: mimeType, SizeBytes: int64(len(data)), File: meta,
		storageKey: "ext-clients/" + util.UUIDToString(ws) + "/" + c.ID + "/" + uuid.NewString()}
	if _, err := a.Files.Upload(r.Context(), f.storageKey, data, mimeType, meta.Name); err != nil {
		respondError(w, http.StatusBadGateway, "falha ao guardar o arquivo")
		return
	}
	if err := a.DB.QueryRow(r.Context(), `INSERT INTO ext_client_file
		(workspace_id, client_id, category, variant, name, mime_type, size_bytes, font_family, font_weight, font_italic, storage_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id::text`,
		ws, c.ID, f.Category, f.Variant, f.Name, f.MimeType, f.SizeBytes, f.FontFamily, f.FontWeight, f.FontItalic, f.storageKey).Scan(&f.ID); err != nil {
		a.Files.Delete(r.Context(), f.storageKey)
		respondError(w, http.StatusInternalServerError, "failed to save file")
		return
	}
	respond(w, http.StatusCreated, f)
}

func (a *API) deleteClientFile(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	id, err := util.ParseUUID(chi.URLParam(r, "child"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var key string
	err = a.DB.QueryRow(r.Context(), `DELETE FROM ext_client_file WHERE workspace_id = $1 AND client_id = $2 AND id = $3 RETURNING storage_key`, ws, c.ID, id).Scan(&key)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete file")
		return
	case a.Files != nil:
		a.Files.Delete(r.Context(), key)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) putCatalogItem(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	var item client.CatalogItem
	if !decodeBody(w, r, &item) || !valid(w, item.Normalize()) {
		return
	}
	if err := a.saveCatalogItem(r.Context(), ws, c.ID, item); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save model")
		return
	}
	respond(w, http.StatusOK, item)
}

func (a *API) deleteCatalogItem(w http.ResponseWriter, r *http.Request) {
	ws, c, ok := a.ownClient(w, r)
	if !ok {
		return
	}
	var key string
	err := a.DB.QueryRow(r.Context(), `DELETE FROM ext_catalog_item WHERE workspace_id = $1 AND client_id = $2 AND code = $3 RETURNING preview_key`,
		ws, c.ID, chi.URLParam(r, "child")).Scan(&key)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete model")
		return
	case key != "" && a.Files != nil:
		a.Files.Delete(r.Context(), key)
	}
	w.WriteHeader(http.StatusNoContent)
}

// readLimited reads a raw body, reporting false when it exceeds limit.
func readLimited(r io.Reader, limit int) ([]byte, bool) {
	var buf bytes.Buffer
	n, err := buf.ReadFrom(io.LimitReader(r, int64(limit)+1))
	return buf.Bytes(), err == nil && n <= int64(limit)
}
