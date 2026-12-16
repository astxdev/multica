// The agent card (RF-21): one read model joining what defines an agent, plus
// the two fields only the fork owns (responsible human and contracts).
// Mounted under /api/ext behind the owner/admin and human-actor guards.
package ext

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/util"
)

// AgentCard is everything an administrator needs to know about one agent.
type AgentCard struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Instructions     string          `json:"instructions"`
	Harness          string          `json:"harness"`
	Runtime          string          `json:"runtime"`
	Model            string          `json:"model"`
	FallbackModel    string          `json:"fallback_model"`
	GuardrailProfile string          `json:"guardrail_profile"`
	Skills           []string        `json:"skills"`
	Version          *int            `json:"version"`
	OwnerUserID      *string         `json:"owner_user_id"`
	InputSchema      json.RawMessage `json:"input_schema"`
	OutputSchema     json.RawMessage `json:"output_schema"`
}

// MemberRef is a workspace member who can be made responsible for an agent.
type MemberRef struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

func (a *API) mountAgentCards(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagVersions))
		r.Get("/agent-cards", a.listAgentCards)
		r.Put("/agent-cards/{id}", a.saveAgentCard)
	})
}

func (a *API) listAgentCards(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT ag.id::text, ag.name, ag.instructions,
		  COALESCE(rt.provider, ''), COALESCE(rt.name, ''),
		  COALESCE(m.display_name, ag.model, ''), COALESCE(fm.display_name, ''),
		  COALESCE(gp.name, ''),
		  COALESCE((SELECT array_agg(s.name ORDER BY s.name) FROM agent_skill ask JOIN skill s ON s.id = ask.skill_id
		            WHERE ask.agent_id = ag.id AND ask.enabled = TRUE), '{}'),
		  (SELECT max(version) FROM ext_agent_version v WHERE v.agent_id = ag.id),
		  p.owner_user_id::text, p.input_schema, p.output_schema
		FROM agent ag
		LEFT JOIN agent_runtime rt ON rt.id = ag.runtime_id
		LEFT JOIN ext_agent_model b ON b.agent_id = ag.id AND b.workspace_id = ag.workspace_id
		LEFT JOIN ext_model m ON m.id = b.model_id AND m.workspace_id = ag.workspace_id
		LEFT JOIN ext_model fm ON fm.id = b.fallback_model_id AND fm.workspace_id = ag.workspace_id
		LEFT JOIN ext_agent_guardrail g ON g.agent_id = ag.id AND g.workspace_id = ag.workspace_id
		LEFT JOIN ext_guardrail_profile gp ON gp.id = g.profile_id AND gp.workspace_id = ag.workspace_id
		LEFT JOIN ext_agent_profile p ON p.agent_id = ag.id AND p.workspace_id = ag.workspace_id
		WHERE ag.workspace_id = $1 AND ag.archived_at IS NULL
		ORDER BY ag.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}
	cards, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (AgentCard, error) {
		var c AgentCard
		var in, out []byte
		err := row.Scan(&c.ID, &c.Name, &c.Instructions, &c.Harness, &c.Runtime, &c.Model, &c.FallbackModel,
			&c.GuardrailProfile, &c.Skills, &c.Version, &c.OwnerUserID, &in, &out)
		c.InputSchema, c.OutputSchema = in, out
		return c, err
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read agents")
		return
	}
	rows, err = a.DB.Query(r.Context(), `
		SELECT u.id::text, u.name FROM member m JOIN "user" u ON u.id = m.user_id
		WHERE m.workspace_id = $1 ORDER BY u.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list members")
		return
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (MemberRef, error) {
		var m MemberRef
		return m, row.Scan(&m.UserID, &m.Name)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read members")
		return
	}
	if cards == nil {
		cards = []AgentCard{}
	}
	if members == nil {
		members = []MemberRef{}
	}
	respond(w, http.StatusOK, map[string]any{"agents": cards, "members": members})
}

// normalizeSchema maps an absent or null contract to SQL NULL and rejects
// anything that is not a compilable JSON Schema object.
func normalizeSchema(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, errors.New("a contract must be a JSON Schema object")
	}
	return raw, nil
}

func (a *API) saveAgentCard(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		OwnerUserID  *string         `json:"owner_user_id"`
		InputSchema  json.RawMessage `json:"input_schema"`
		OutputSchema json.RawMessage `json:"output_schema"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<17)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	input, err1 := normalizeSchema(in.InputSchema)
	output, err2 := normalizeSchema(in.OutputSchema)
	if err := errors.Join(err1, err2); err != nil {
		respondError(w, http.StatusBadRequest, "a contract must be a JSON Schema object")
		return
	}
	var owner pgtype.UUID
	if in.OwnerUserID != nil {
		var err error
		if owner, err = util.ParseUUID(*in.OwnerUserID); err != nil {
			respondError(w, http.StatusBadRequest, "invalid owner id")
			return
		}
	}
	// INSERT ... SELECT doubles as the check that the agent and the owner
	// both belong to this workspace.
	tag, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_agent_profile (agent_id, workspace_id, owner_user_id, input_schema, output_schema)
		SELECT ag.id, ag.workspace_id, $3::uuid, $4::jsonb, $5::jsonb FROM agent ag
		WHERE ag.id = $2 AND ag.workspace_id = $1
		  AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM member m WHERE m.workspace_id = $1 AND m.user_id = $3::uuid))
		ON CONFLICT (agent_id) DO UPDATE SET owner_user_id = EXCLUDED.owner_user_id,
		  input_schema = EXCLUDED.input_schema, output_schema = EXCLUDED.output_schema, updated_at = now()`,
		ws, id, owner, input, output)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save agent card")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "agent or owner not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
