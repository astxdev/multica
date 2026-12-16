// Human-facing API for skill versions, version pins and the per-run history
// (RF-16, RF-17, RF-22, RF-32). Mounted under /api/ext behind the owner/admin
// and human-actor guards.
package ext

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/multica-ai/multica/server/internal/util"
)

func (a *API) mountVersions(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.requireFlag(FlagVersions))
		r.Get("/skills", a.listSkillVersions)
		r.Post("/skills/{id}/versions", a.publishSkill)
		r.Get("/skill-pins", a.listSkillPins)
		r.Put("/skill-pins", a.setSkillPin)
		r.Get("/runs", a.listRuns)
	})
}

// SkillVersionRef is one published version of a skill.
type SkillVersionRef struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
}

// SkillVersions is one workspace skill with its published versions.
type SkillVersions struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	HasDraft bool              `json:"has_draft"`
	Versions []SkillVersionRef `json:"versions"`
}

func (a *API) listSkillVersions(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	// has_draft compares the live skill (row + files) with the latest snapshot.
	rows, err := a.DB.Query(r.Context(), `
		SELECT s.id::text, s.name,
		  COALESCE((SELECT sv.content IS DISTINCT FROM s.content
		              OR sv.description IS DISTINCT FROM s.description
		              OR sv.files IS DISTINCT FROM COALESCE((SELECT jsonb_agg(jsonb_build_object('path', f.path, 'content', f.content) ORDER BY f.path) FROM skill_file f WHERE f.skill_id = s.id), '[]'::jsonb)
		            FROM ext_skill_version sv WHERE sv.skill_id = s.id ORDER BY sv.version DESC LIMIT 1), true),
		  COALESCE((SELECT jsonb_agg(jsonb_build_object('id', sv.id, 'version', sv.version, 'created_at', sv.created_at) ORDER BY sv.version DESC)
		            FROM ext_skill_version sv WHERE sv.skill_id = s.id), '[]'::jsonb)
		FROM skill s WHERE s.workspace_id = $1 ORDER BY s.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list skills")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SkillVersions, error) {
		var s SkillVersions
		var raw []byte
		if err := row.Scan(&s.ID, &s.Name, &s.HasDraft, &raw); err != nil {
			return s, err
		}
		return s, json.Unmarshal(raw, &s.Versions)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read skills")
		return
	}
	if out == nil {
		out = []SkillVersions{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) publishSkill(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	userID, err := util.ParseUUID(r.Header.Get("X-User-ID"))
	if err != nil {
		respondError(w, http.StatusUnauthorized, "missing user")
		return
	}
	// One statement: snapshot of the row and its files plus the next number.
	tag, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_skill_version (workspace_id, skill_id, version, description, content, files, created_by)
		SELECT s.workspace_id, s.id,
		  COALESCE((SELECT max(version) FROM ext_skill_version WHERE skill_id = s.id), 0) + 1,
		  s.description, s.content,
		  COALESCE((SELECT jsonb_agg(jsonb_build_object('path', f.path, 'content', f.content) ORDER BY f.path) FROM skill_file f WHERE f.skill_id = s.id), '[]'::jsonb),
		  $3
		FROM skill s WHERE s.id = $2 AND s.workspace_id = $1`, ws, id, userID)
	var pgErr *pgconn.PgError
	switch {
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		respondError(w, http.StatusConflict, "another version was published at the same time, try again")
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to publish skill")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "skill not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// SkillPin is one agent-skill assignment and its pinned version, if any.
type SkillPin struct {
	AgentID   string  `json:"agent_id"`
	AgentName string  `json:"agent_name"`
	SkillID   string  `json:"skill_id"`
	VersionID *string `json:"version_id"`
}

func (a *API) listSkillPins(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT ag.id::text, ag.name, ask.skill_id::text, p.version_id::text
		FROM agent_skill ask
		JOIN agent ag ON ag.id = ask.agent_id
		LEFT JOIN ext_agent_skill_pin p ON p.agent_id = ask.agent_id AND p.skill_id = ask.skill_id
		WHERE ag.workspace_id = $1 AND ag.archived_at IS NULL AND ask.enabled = TRUE
		ORDER BY ag.name`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list assignments")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SkillPin, error) {
		var p SkillPin
		return p, row.Scan(&p.AgentID, &p.AgentName, &p.SkillID, &p.VersionID)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read assignments")
		return
	}
	if out == nil {
		out = []SkillPin{}
	}
	respond(w, http.StatusOK, out)
}

func (a *API) setSkillPin(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	var in struct {
		AgentID   string  `json:"agent_id"`
		SkillID   string  `json:"skill_id"`
		VersionID *string `json:"version_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	agentID, err1 := util.ParseUUID(in.AgentID)
	skillID, err2 := util.ParseUUID(in.SkillID)
	if err1 != nil || err2 != nil {
		respondError(w, http.StatusBadRequest, "invalid agent or skill id")
		return
	}
	if in.VersionID == nil {
		if _, err := a.DB.Exec(r.Context(), `DELETE FROM ext_agent_skill_pin WHERE workspace_id = $1 AND agent_id = $2 AND skill_id = $3`, ws, agentID, skillID); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to clear pin")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	versionID, err := util.ParseUUID(*in.VersionID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "invalid version id")
		return
	}
	// INSERT ... SELECT doubles as the check that agent, skill and version
	// belong together and to this workspace.
	tag, err := a.DB.Exec(r.Context(), `
		INSERT INTO ext_agent_skill_pin (agent_id, skill_id, workspace_id, version_id)
		SELECT ag.id, sv.skill_id, ag.workspace_id, sv.id
		FROM agent ag, ext_skill_version sv
		WHERE ag.id = $2 AND ag.workspace_id = $1 AND sv.id = $4 AND sv.skill_id = $3 AND sv.workspace_id = $1
		ON CONFLICT (agent_id, skill_id) DO UPDATE SET version_id = EXCLUDED.version_id, updated_at = now()`,
		ws, agentID, skillID, versionID)
	switch {
	case err != nil:
		respondError(w, http.StatusInternalServerError, "failed to pin version")
	case tag.RowsAffected() == 0:
		respondError(w, http.StatusNotFound, "agent or version not found")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// Run is one agent execution with its usage (RF-32). CostUSD is nil when the
// provider did not report a price.
type Run struct {
	ID              string    `json:"id"`
	AgentName       string    `json:"agent_name"`
	AgentVersion    *int      `json:"agent_version"`
	Status          string    `json:"status"`
	Input           string    `json:"input"`
	Output          string    `json:"output"`
	Error           string    `json:"error"`
	Models          string    `json:"models"`
	InputTokens     int64     `json:"input_tokens"`
	OutputTokens    int64     `json:"output_tokens"`
	CostUSD         *float64  `json:"cost_usd"`
	DurationSeconds *int64    `json:"duration_seconds"`
	Blocks          int64     `json:"blocks"`
	CreatedAt       time.Time `json:"created_at"`
}

func (a *API) listRuns(w http.ResponseWriter, r *http.Request) {
	ws, ok := scope(w, r)
	if !ok {
		return
	}
	rows, err := a.DB.Query(r.Context(), `
		SELECT t.id::text, ag.name, tv.version,
		  CASE WHEN t.status = 'failed' AND t.error LIKE '%error_max_budget_usd%' THEN 'cost_exceeded' ELSE t.status END,
		  left(COALESCE(t.trigger_summary, t.handoff_note, ''), 4000),
		  left(COALESCE(t.result->>'output', ''), 4000),
		  left(COALESCE(t.error, ''), 500),
		  COALESCE(u.models, ''), COALESCE(u.input_tokens, 0), COALESCE(u.output_tokens, 0),
		  u.ticks::float8 / 1e10,
		  EXTRACT(EPOCH FROM t.completed_at - t.started_at)::bigint,
		  (SELECT count(*) FROM ext_guardrail_event e WHERE e.workspace_id = $1 AND e.task_id = t.id AND e.status IN ('blocked', 'denied', 'expired')),
		  t.created_at
		FROM agent_task_queue t
		JOIN agent ag ON ag.id = t.agent_id AND ag.workspace_id = $1
		LEFT JOIN ext_task_agent_version tv ON tv.task_id = t.id
		LEFT JOIN LATERAL (
		  SELECT string_agg(DISTINCT model, ', ') AS models,
		         sum(input_tokens + cache_read_tokens + cache_write_tokens)::bigint AS input_tokens,
		         sum(output_tokens)::bigint AS output_tokens,
		         sum(cost_usd_ticks) AS ticks
		  FROM task_usage WHERE task_id = t.id) u ON true
		ORDER BY t.created_at DESC LIMIT 100`, ws)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to list runs")
		return
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Run, error) {
		var x Run
		return x, row.Scan(&x.ID, &x.AgentName, &x.AgentVersion, &x.Status, &x.Input, &x.Output, &x.Error, &x.Models, &x.InputTokens, &x.OutputTokens, &x.CostUSD, &x.DurationSeconds, &x.Blocks, &x.CreatedAt)
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to read runs")
		return
	}
	if out == nil {
		out = []Run{}
	}
	respond(w, http.StatusOK, out)
}
