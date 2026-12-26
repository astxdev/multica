// Database access for the agency's client records. Every query filters by
// workspace; the rules themselves live in the client package.
package ext

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/ext/client"
)

// ClientRecord is a client as the UI sees it: the key itself is never stored.
type ClientRecord struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	HasKey    bool   `json:"has_key"`
	client.Profile
}

// ClientDetail is a record with everything attached to it.
type ClientDetail struct {
	ClientRecord
	Folders []client.MediaFolder `json:"folders"`
	Files   []ClientFile         `json:"files"`
	Catalog []ClientCatalogItem  `json:"catalog"`
}

// ClientFile is a stored brand file.
type ClientFile struct {
	ID         string `json:"id"`
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	storageKey string
	client.File
}

// ClientCatalogItem is a registered model and whether it has a thumbnail.
type ClientCatalogItem struct {
	client.CatalogItem
	previewKey string
	HasPreview bool `json:"has_preview"`
}

const clientSelect = `SELECT id::text, COALESCE(project_id::text, ''), key_hash IS NOT NULL, name, document, services, brand, catalog_style FROM ext_client`

func scanClient(row pgx.Row) (ClientRecord, error) {
	var c ClientRecord
	var brand []byte
	if err := row.Scan(&c.ID, &c.ProjectID, &c.HasKey, &c.Name, &c.Document, &c.Services, &brand, &c.CatalogStyle); err != nil {
		return c, err
	}
	if err := json.Unmarshal(brand, &c.Brand); err != nil {
		return c, err
	}
	if c.Brand.Palette == nil {
		c.Brand.Palette = []client.Color{}
	}
	if c.Brand.Rules == nil {
		c.Brand.Rules = []string{}
	}
	return c, nil
}

func (a *API) client(ctx context.Context, ws, id pgtype.UUID) (ClientRecord, error) {
	return scanClient(a.DB.QueryRow(ctx, clientSelect+` WHERE workspace_id = $1 AND id = $2`, ws, id))
}

func (a *API) clientFolders(ctx context.Context, ws pgtype.UUID, clientID string) ([]client.MediaFolder, error) {
	rows, err := a.DB.Query(ctx, `SELECT id::text, kind, drive_folder_id, label FROM ext_client_media_folder
		WHERE workspace_id = $1 AND client_id = $2 ORDER BY kind, created_at`, ws, clientID)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row pgx.CollectableRow) (f client.MediaFolder, err error) {
		return f, row.Scan(&f.ID, &f.Kind, &f.DriveFolderID, &f.Label)
	})
}

const clientFileSelect = `SELECT id::text, mime_type, size_bytes, storage_key, category, variant, name, font_family, font_weight, font_italic FROM ext_client_file`

func scanClientFile(row pgx.CollectableRow) (f ClientFile, err error) {
	return f, row.Scan(&f.ID, &f.MimeType, &f.SizeBytes, &f.storageKey, &f.Category, &f.Variant, &f.Name, &f.FontFamily, &f.FontWeight, &f.FontItalic)
}

func (a *API) clientFiles(ctx context.Context, ws pgtype.UUID, clientID string) ([]ClientFile, error) {
	rows, err := a.DB.Query(ctx, clientFileSelect+` WHERE workspace_id = $1 AND client_id = $2 ORDER BY category, name`, ws, clientID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanClientFile)
}

func (a *API) clientCatalog(ctx context.Context, ws pgtype.UUID, clientID string) ([]ClientCatalogItem, error) {
	rows, err := a.DB.Query(ctx, `SELECT code, name, format, figma_node_id, preview_key FROM ext_catalog_item
		WHERE workspace_id = $1 AND client_id = $2 ORDER BY code`, ws, clientID)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row pgx.CollectableRow) (i ClientCatalogItem, err error) {
		err = row.Scan(&i.Code, &i.Name, &i.Format, &i.FigmaNodeID, &i.previewKey)
		i.HasPreview = i.previewKey != ""
		return i, err
	})
}

func (a *API) saveCatalogItem(ctx context.Context, ws pgtype.UUID, clientID string, item client.CatalogItem) error {
	_, err := a.DB.Exec(ctx, `INSERT INTO ext_catalog_item (workspace_id, client_id, code, name, format, figma_node_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (client_id, code) DO UPDATE SET name = EXCLUDED.name, format = EXCLUDED.format, figma_node_id = EXCLUDED.figma_node_id, updated_at = now()`,
		ws, clientID, item.Code, item.Name, item.Format, item.FigmaNodeID)
	return err
}

// collect is pgx.CollectRows that answers [] instead of null in JSON.
func collect[T any](rows pgx.Rows, fn pgx.RowToFunc[T]) ([]T, error) {
	out, err := pgx.CollectRows(rows, fn)
	if err == nil && out == nil {
		out = []T{}
	}
	return out, err
}

func uniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
