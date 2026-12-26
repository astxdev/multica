// The agents' read side of the client records, under /api/ext-brand. It answers
// with the same shapes as the ASTX platform's ingest API, so the existing tools
// (astx-video, astx-design) work by changing ASTX_BRAND_URL and
// ASTX_INGEST_KEY. A key reads exactly one client; agents cannot reach another.
package ext

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext/client"
	"github.com/multica-ai/multica/server/internal/util"
)

// clientLinkTTL matches the platform: download links live for one hour.
const clientLinkTTL = time.Hour

// MountAgentClients registers the public, key-authenticated routes.
func (a *API) MountAgentClients(r chi.Router) {
	r.Route("/api/ext-brand", func(r chi.Router) {
		r.Use(a.requireFlag(FlagClients))
		r.Get("/brand-files", a.withClientKey(a.agentBrandFiles))
		r.Get("/brand-references", a.withClientKey(a.agentReferences))
		r.Get("/media-folders", a.withClientKey(a.agentMediaFolders))
		r.Get("/brand-catalog", a.withClientKey(a.agentCatalog))
		r.Post("/brand-catalog/items", a.withClientKey(a.agentSaveItem))
		r.Post("/brand-catalog/items/{code}/preview", a.withClientKey(a.agentSavePreview))
		// Signed links handed out above; no key needed.
		r.Get("/download/{client}/{kind}/{ref}", a.agentDownload)
	})
}

type keyedClient struct {
	ws      pgtype.UUID
	keyHash []byte
	record  ClientRecord
}

func agentError(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]any{"error": map[string]string{"code": code}})
}

// clientWhere loads one client with the columns the agent side needs.
func (a *API) clientWhere(ctx context.Context, where string, arg any) (keyedClient, error) {
	var k keyedClient
	var brand []byte
	err := a.DB.QueryRow(ctx, `SELECT workspace_id, key_hash, id::text, name, brand, catalog_style FROM ext_client WHERE `+where, arg).
		Scan(&k.ws, &k.keyHash, &k.record.ID, &k.record.Name, &brand, &k.record.CatalogStyle)
	if err == nil {
		err = json.Unmarshal(brand, &k.record.Brand)
	}
	return k, err
}

func (a *API) withClientKey(next func(http.ResponseWriter, *http.Request, keyedClient)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || key == "" {
			agentError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		k, err := a.clientWhere(r.Context(), "key_hash = $1", clientKeyHash(key))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			agentError(w, http.StatusUnauthorized, "unauthorized")
		case err != nil:
			agentError(w, http.StatusServiceUnavailable, "unavailable")
		default:
			next(w, r, k)
		}
	}
}

// signClientLink ties a link to one object and expiry. The secret is the stored
// key hash, so revoking or replacing the key also kills the links.
func signClientLink(keyHash []byte, kind, ref string, exp int64) string {
	mac := hmac.New(sha256.New, keyHash)
	mac.Write([]byte(kind + "\n" + ref + "\n" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

func (k keyedClient) link(r *http.Request, kind, ref string) string {
	base := strings.TrimRight(os.Getenv("MULTICA_PUBLIC_URL"), "/")
	if base == "" {
		base = "http://" + r.Host
	}
	exp := time.Now().Add(clientLinkTTL).Unix()
	return base + "/api/ext-brand/download/" + k.record.ID + "/" + kind + "/" + ref +
		"?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + signClientLink(k.keyHash, kind, ref, exp)
}

func (a *API) agentBrandFiles(w http.ResponseWriter, r *http.Request, k keyedClient) {
	files, err := a.clientFiles(r.Context(), k.ws, k.record.ID)
	if err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	out := []map[string]any{}
	for _, f := range files {
		if f.Category != "logo" && f.Category != "font" {
			continue
		}
		var variant, font any
		if f.Variant != "" {
			variant = f.Variant
		}
		if f.Category == "font" && f.FontFamily != "" {
			font = map[string]any{"family": f.FontFamily, "weight": f.FontWeight, "italic": f.FontItalic}
		}
		out = append(out, map[string]any{"id": f.ID, "category": f.Category, "variant": variant, "name": f.Name,
			"mime_type": f.MimeType, "size_bytes": f.SizeBytes, "download_url": k.link(r, "file", f.ID), "font": font})
	}
	respond(w, http.StatusOK, map[string]any{"files": out})
}

func (a *API) agentReferences(w http.ResponseWriter, r *http.Request, k keyedClient) {
	files, err := a.clientFiles(r.Context(), k.ws, k.record.ID)
	if err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	out := []map[string]any{}
	for _, f := range files {
		if f.Category == "reference" {
			out = append(out, map[string]any{"id": f.ID, "image_url": k.link(r, "file", f.ID), "summary": nil, "dials": nil, "has_suggestion": false})
		}
	}
	respond(w, http.StatusOK, map[string]any{"references": out})
}

func (a *API) agentMediaFolders(w http.ResponseWriter, r *http.Request, k keyedClient) {
	folders, err := a.clientFolders(r.Context(), k.ws, k.record.ID)
	if err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	respond(w, http.StatusOK, map[string]any{"folders": folders})
}

func (a *API) agentCatalog(w http.ResponseWriter, r *http.Request, k keyedClient) {
	items, err := a.clientCatalog(r.Context(), k.ws, k.record.ID)
	if err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	out := []map[string]any{}
	for _, i := range items {
		var preview any
		if i.previewKey != "" {
			preview = k.link(r, "preview", i.Code)
		}
		out = append(out, map[string]any{"code": i.Code, "name": i.Name, "format": i.Format, "figma_node_id": i.FigmaNodeID, "preview_url": preview})
	}
	var figma any
	if k.record.Brand.FigmaURL != "" {
		figma = map[string]string{"url": k.record.Brand.FigmaURL, "page": k.record.Brand.FigmaPage}
	}
	status := "draft"
	if len(out) > 0 {
		status = "approved"
	}
	respond(w, http.StatusOK, map[string]any{"client": k.record.Name, "style_text": k.record.CatalogStyle, "figma": figma, "status": status, "items": out})
}

func (a *API) agentSaveItem(w http.ResponseWriter, r *http.Request, k keyedClient) {
	var item client.CatalogItem
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&item); err != nil {
		agentError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	if err := item.Normalize(); err != nil {
		agentError(w, http.StatusUnprocessableEntity, "invalid_payload")
		return
	}
	if err := a.saveCatalogItem(r.Context(), k.ws, k.record.ID, item); err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	respond(w, http.StatusOK, map[string]string{"outcome": "saved", "code": item.Code})
}

var previewTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true}

func (a *API) agentSavePreview(w http.ResponseWriter, r *http.Request, k keyedClient) {
	code := chi.URLParam(r, "code")
	var old string
	err := pgx.ErrNoRows
	if client.ValidCatalogCode(code) {
		err = a.DB.QueryRow(r.Context(), `SELECT preview_key FROM ext_catalog_item WHERE workspace_id = $1 AND client_id = $2 AND code = $3`, k.ws, k.record.ID, code).Scan(&old)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		agentError(w, http.StatusNotFound, "item_not_found")
		return
	}
	if err != nil || a.Files == nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	data, ok := readLimited(r.Body, client.MaxPreviewBytes)
	if !ok {
		agentError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
		return
	}
	mimeType := http.DetectContentType(data)
	if !previewTypes[mimeType] {
		agentError(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
		return
	}
	key := "ext-clients/" + util.UUIDToString(k.ws) + "/" + k.record.ID + "/preview-" + uuid.NewString()
	if _, err := a.Files.Upload(r.Context(), key, data, mimeType, code); err != nil {
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	if _, err := a.DB.Exec(r.Context(), `UPDATE ext_catalog_item SET preview_key = $4, updated_at = now() WHERE workspace_id = $1 AND client_id = $2 AND code = $3`, k.ws, k.record.ID, code, key); err != nil {
		a.Files.Delete(r.Context(), key)
		agentError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	if old != "" {
		a.Files.Delete(r.Context(), old)
	}
	respond(w, http.StatusOK, map[string]string{"outcome": "saved", "code": code})
}

// agentDownload serves a file or thumbnail to whoever holds its signed link.
func (a *API) agentDownload(w http.ResponseWriter, r *http.Request) {
	clientID, kind, ref := chi.URLParam(r, "client"), chi.URLParam(r, "kind"), chi.URLParam(r, "ref")
	exp, _ := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	id, err := util.ParseUUID(clientID)
	var k keyedClient
	if err == nil {
		k, err = a.clientWhere(r.Context(), "id = $1", id)
	}
	if err != nil || len(k.keyHash) == 0 || exp < time.Now().Unix() ||
		!hmac.Equal([]byte(r.URL.Query().Get("sig")), []byte(signClientLink(k.keyHash, kind, ref, exp))) {
		agentError(w, http.StatusForbidden, "invalid_link")
		return
	}
	var key, name string
	switch kind {
	case "file":
		err = a.DB.QueryRow(r.Context(), `SELECT storage_key, name FROM ext_client_file WHERE client_id = $1 AND workspace_id = $2 AND id::text = $3`, id, k.ws, ref).Scan(&key, &name)
	case "preview":
		name = ref
		err = a.DB.QueryRow(r.Context(), `SELECT preview_key FROM ext_catalog_item WHERE client_id = $1 AND workspace_id = $2 AND code = $3`, id, k.ws, ref).Scan(&key)
	default:
		err = pgx.ErrNoRows
	}
	if err != nil || key == "" || a.Files == nil {
		agentError(w, http.StatusNotFound, "not_found")
		return
	}
	body, err := a.Files.GetReader(r.Context(), key)
	if err != nil {
		agentError(w, http.StatusNotFound, "not_found")
		return
	}
	defer body.Close()
	// Uploaded content is never rendered on the app's origin (SVG can script).
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, body)
}
