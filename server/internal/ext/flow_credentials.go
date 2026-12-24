// Credentials the HTTP node sends: one header for one host. The value is
// sealed with EXT_SECRETS_KEY and never returned by the API.
package ext

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

var (
	credentialHost   = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
	credentialHeader = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

const credentialColumns = `jsonb_build_object('id', id, 'name', name, 'host', host, 'header', header)`

func (a *API) listCredentials(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `SELECT COALESCE(jsonb_agg(`+credentialColumns+` ORDER BY name), '[]') FROM ext_flow_credential WHERE workspace_id = $1`, ws).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list credentials")
		return
	}
	respond(w, http.StatusOK, json.RawMessage(out))
}

func (a *API) createCredential(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	user, ok := userID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   string `json:"name"`
		Host   string `json:"host"`
		Header string `json:"header"`
		Value  string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid body")
		return
	}
	in.Name, in.Value, in.Header = strings.TrimSpace(in.Name), strings.TrimSpace(in.Value), strings.TrimSpace(in.Header)
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	if in.Header == "" {
		in.Header = "Authorization"
	}
	switch {
	case in.Name == "" || in.Value == "":
		respondError(w, http.StatusBadRequest, "informe o nome e o valor")
		return
	case !credentialHost.MatchString(in.Host):
		respondError(w, http.StatusBadRequest, "informe só o domínio, como api.exemplo.com")
		return
	case !credentialHeader.MatchString(in.Header):
		respondError(w, http.StatusBadRequest, "nome de cabeçalho inválido")
		return
	case strings.ContainsAny(in.Value, "\r\n"):
		respondError(w, http.StatusBadRequest, "o valor precisa ter uma linha só")
		return
	}
	box, err := SecretBoxFromEnv()
	if err != nil {
		respondError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	sealed, err := box.Seal(in.Value)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to seal the value")
		return
	}
	var out []byte
	if err := a.DB.QueryRow(r.Context(), `
		INSERT INTO ext_flow_credential (workspace_id, name, host, header, value_enc, created_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING `+credentialColumns, ws, in.Name, in.Host, in.Header, sealed, user).Scan(&out); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save the credential")
		return
	}
	respond(w, http.StatusCreated, json.RawMessage(out))
}

func (a *API) deleteCredential(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tag, err := a.DB.Exec(r.Context(), `DELETE FROM ext_flow_credential WHERE workspace_id = $1 AND id = $2`, ws, id)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete the credential")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "credential not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
