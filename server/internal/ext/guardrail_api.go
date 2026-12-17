// Human-facing guardrail API: profiles, agent assignment, workspace policy
// and the approval queue. Mounted under /api/ext behind the owner/admin and
// human-actor guards.
package ext

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/multica-ai/multica/server/internal/util"
)

func (a *API) mountGuardrails(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagGuardrails))
		r.Get("/guardrails/profiles", a.listProfiles)
		r.Post("/guardrails/profiles", a.saveProfile)
		r.Put("/guardrails/profiles/{id}", a.saveProfile)
		r.Delete("/guardrails/profiles/{id}", a.deleteProfile)
		r.Get("/guardrails/agents", a.listAgentProfiles)
		r.Put("/guardrails/agents/{id}", a.bindProfile)
		r.Delete("/guardrails/agents/{id}", a.unbindProfile)
		r.Get("/guardrails/policy", a.getPolicy)
		r.Put("/guardrails/policy", a.putPolicy)
		r.Get("/guardrails/events", a.listEvents)
		r.Post("/guardrails/events/{id}/decision", a.decideEvent)
	})
}

// Profile is a named, reusable set of rules.
type Profile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Rules Rules  `json:"rules"`
}

func validRules(r Rules) bool {
	return r.MaxTurns >= 0 && r.MaxCostUSD >= 0
}

func (a *API) listProfiles(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `SELECT id::text, name, rules FROM ext_guardrail_profile WHERE workspace_id = $1 ORDER BY name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list profiles")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Profile, error) {
		var p Profile
		var raw []byte
		if err := row.Scan(&p.ID, &p.Name, &raw); err != nil {
			return p, err
		}
		return p, json.Unmarshal(raw, &p.Rules)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read profiles")
		return
	}
	if out == nil {
		out = []Profile{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) saveProfile(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var in Profile
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !validRules(in.Rules) {
		respondError(w, http.StatusBadRequest, "name is required and limits must not be negative")
		return
	}
	if in.Rules.IsZero() {
		respondError(w, http.StatusBadRequest, "a profile must restrict at least one thing")
		return
	}
	raw, err := json.Marshal(in.Rules)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid rules")
		return
	}
	status := http.StatusCreated
	query := `INSERT INTO ext_guardrail_profile (workspace_id, name, rules) VALUES ($1, $2, $3) RETURNING id::text`
	args := []any{ws, in.Name, raw}
	if r.Method == http.MethodPut {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		status = http.StatusOK
		query = `UPDATE ext_guardrail_profile SET name = $2, rules = $3, updated_at = now() WHERE workspace_id = $1 AND id = $4 RETURNING id::text`
		args = append(args, id)
	}
	err = a.DB.QueryRow(r.Context(), query, args...).Scan(&in.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "profile not found")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save profile")
	default:
		respond(w, status, in)
	}
}

func (a *API) deleteProfile(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// Deleting a profile in use would silently lift the limits of its agents.
	var inUse bool
	if err := a.DB.QueryRow(r.Context(), `
		SELECT EXISTS (SELECT 1 FROM ext_agent_guardrail b JOIN agent ag ON ag.id = b.agent_id
		WHERE b.workspace_id = $1 AND b.profile_id = $2)`, ws, id).Scan(&inUse); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to check profile usage")
		return
	}
	if inUse {
		respondError(w, http.StatusConflict, "profile is assigned to at least one agent")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `DELETE FROM ext_guardrail_profile WHERE workspace_id = $1 AND id = $2`, ws, id)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to delete profile")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "profile not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// AgentProfile is one agent with its assigned profile, if any.
type AgentProfile struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	ProfileID *string `json:"profile_id"`
}

func (a *API) listAgentProfiles(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT ag.id::text, ag.name, b.profile_id::text
		FROM agent ag
		LEFT JOIN ext_agent_guardrail b ON b.agent_id = ag.id AND b.workspace_id = ag.workspace_id
		WHERE ag.workspace_id = $1 AND ag.archived_at IS NULL ORDER BY ag.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (AgentProfile, error) {
		var p AgentProfile
		return p, row.Scan(&p.ID, &p.Name, &p.ProfileID)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read agents")
		return
	}
	if out == nil {
		out = []AgentProfile{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) bindProfile(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	agentID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		ProfileID string `json:"profile_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	profileID, err := util.ParseUUID(in.ProfileID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid profile id")
		return
	}
	// INSERT ... SELECT doubles as the ownership check for agent and profile.
	tag, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_agent_guardrail (agent_id, workspace_id, profile_id)
		SELECT ag.id, ag.workspace_id, p.id FROM agent ag, ext_guardrail_profile p
		WHERE ag.id = $1 AND ag.workspace_id = $2 AND p.id = $3 AND p.workspace_id = $2
		ON CONFLICT (agent_id) DO UPDATE SET profile_id = EXCLUDED.profile_id, updated_at = now()`,
		agentID, ws, profileID)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to assign profile")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "agent or profile not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) unbindProfile(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_agent_guardrail WHERE agent_id = $1 AND workspace_id = $2`, id, ws); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to remove profile")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) getPolicy(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var rules Rules
	var raw []byte
	err := a.DB.QueryRow(r.Context(), `SELECT rules FROM ext_workspace_policy WHERE workspace_id = $1`, ws).Scan(&raw)
	if err == nil {
		err = json.Unmarshal(raw, &rules)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		respondError(w, http.StatusInternalServerError, "failed to load policy")
		return
	}
	respond(w, http.StatusOK, rules)
}

func (a *API) putPolicy(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var rules Rules
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&rules); err != nil || !validRules(rules) {
		respondError(w, http.StatusBadRequest, "invalid rules")
		return
	}
	var err error
	if rules.IsZero() {
		_, err = a.DB.Exec(r.Context(), `DELETE FROM ext_workspace_policy WHERE workspace_id = $1`, ws)
	} else {
		raw, _ := json.Marshal(rules)
		_, err = a.DB.Exec(r.Context(), `
			INSERT INTO ext_workspace_policy (workspace_id, rules) VALUES ($1, $2)
			ON CONFLICT (workspace_id) DO UPDATE SET rules = EXCLUDED.rules, updated_at = now()`, ws, raw)
	}
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save policy")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Event is one blocked call or approval request.
type Event struct {
	ID        string    `json:"id"`
	AgentName string    `json:"agent_name"`
	Tool      string    `json:"tool"`
	Detail    string    `json:"detail"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	// Pending requests first, so they are never pushed out by the limit.
	rows, err := a.DB.Query(r.Context(), `
		SELECT e.id::text, COALESCE(ag.name, ''), e.tool, e.detail, e.status, e.reason, e.created_at
		FROM ext_guardrail_event e
		LEFT JOIN agent ag ON ag.id = e.agent_id AND ag.workspace_id = e.workspace_id
		WHERE e.workspace_id = $1
		ORDER BY (e.status = 'pending') DESC, e.created_at DESC LIMIT 50`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list events")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var e Event
		return e, row.Scan(&e.ID, &e.AgentName, &e.Tool, &e.Detail, &e.Status, &e.Reason, &e.CreatedAt)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read events")
		return
	}
	if out == nil {
		out = []Event{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) decideEvent(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Approve *bool `json:"approve"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.Approve == nil {
		respondError(w, http.StatusBadRequest, "approve must be true or false")
		return
	}
	status := "denied"
	if *in.Approve {
		status = "approved"
	}
	userID, err := util.ParseUUID(r.Header.Get("X-User-ID"))
	if err != nil {
		respondError(w, http.StatusUnauthorized, "missing user")
		return
	}
	tag, err := a.DB.Exec(r.Context(), `
		UPDATE ext_guardrail_event SET status = $3, decided_by = $4, decided_at = now()
		WHERE id = $2 AND workspace_id = $1 AND status = 'pending'
		  AND created_at >= now() - make_interval(secs => $5)`,
		ws, id, status, userID, approvalTTL.Seconds())
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to save decision")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusConflict, "this request is no longer pending")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
