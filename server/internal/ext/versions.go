// Skill versions (RF-16, RF-17) and agent versions (RF-22). Upstream already
// stores skills and delivers only the assigned ones; this adds immutable
// published snapshots and a record of which agent definition each task ran.
package ext

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// ErrSkillUnpublished means the skill has only ever existed as a draft and
// must not be delivered to an agent (RF-16).
var ErrSkillUnpublished = errors.New("versions: skill has no published version")

// SkillFile is one supporting file of a skill snapshot.
type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillSnapshot is the deliverable content of one published skill version.
type SkillSnapshot struct {
	Description string
	Content     string
	Files       []SkillFile
}

// Versions resolves published skill versions and records agent versions.
type Versions struct {
	DB    db.DBTX
	Flags *featureflag.Service
}

// ResolveSkill returns the version of a skill an agent must receive: the
// pinned one, otherwise the latest published one. A skill that was never
// published yields ErrSkillUnpublished. A nil snapshot with a nil error means
// the feature is off and the live row is used.
func (v *Versions) ResolveSkill(ctx context.Context, agentID, skillID pgtype.UUID) (*SkillSnapshot, error) {
	if v == nil || !enabled(ctx, v.Flags, FlagVersions) {
		return nil, nil
	}
	var snap SkillSnapshot
	var files []byte
	err := v.DB.QueryRow(ctx, `
		SELECT sv.description, sv.content, sv.files
		FROM ext_skill_version sv
		LEFT JOIN ext_agent_skill_pin p ON p.agent_id = $1 AND p.skill_id = sv.skill_id
		WHERE sv.skill_id = $2
		ORDER BY (sv.id = p.version_id) DESC NULLS LAST, sv.version DESC
		LIMIT 1`, agentID, skillID).Scan(&snap.Description, &snap.Content, &files)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSkillUnpublished
	}
	if err != nil {
		return nil, fmt.Errorf("versions: resolve skill: %w", err)
	}
	if err := json.Unmarshal(files, &snap.Files); err != nil {
		return nil, fmt.Errorf("versions: decode skill files: %w", err)
	}
	return &snap, nil
}

// AgentSnapshot is what makes two runs of an agent "the same version".
type AgentSnapshot struct {
	Instructions string   `json:"instructions"`
	Runtime      string   `json:"runtime"`
	Model        string   `json:"model"`
	Guardrails   Rules    `json:"guardrails"`
	Skills       []string `json:"skills"`
	// Card holds the fork-owned fields of the agent card (owner and contracts).
	Card string `json:"card,omitempty"`
}

// RecordTask stores which version of the agent a claimed task runs with,
// creating a new version number when the definition changed since the last
// run. It is bookkeeping: callers log the error and keep going.
func (v *Versions) RecordTask(ctx context.Context, agent db.Agent, harness, model string, taskID pgtype.UUID) error {
	if v == nil || !enabled(ctx, v.Flags, FlagVersions) {
		return nil
	}
	snap := AgentSnapshot{Instructions: agent.Instructions, Runtime: harness, Model: model, Skills: []string{}}
	rules, err := (&Guardrails{DB: v.DB}).RulesFor(ctx, agent.WorkspaceID, agent.ID)
	if err != nil {
		return err
	}
	snap.Guardrails = rules
	err = v.DB.QueryRow(ctx, `
		SELECT jsonb_build_object('owner', owner_user_id, 'input', input_schema, 'output', output_schema)::text
		FROM ext_agent_profile WHERE agent_id = $1 AND workspace_id = $2`, agent.ID, agent.WorkspaceID).Scan(&snap.Card)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("versions: read agent card: %w", err)
	}
	rows, err := v.DB.Query(ctx, `
		SELECT s.name || COALESCE(' v' || (
			SELECT sv.version FROM ext_skill_version sv
			LEFT JOIN ext_agent_skill_pin p ON p.agent_id = ask.agent_id AND p.skill_id = sv.skill_id
			WHERE sv.skill_id = s.id
			ORDER BY (sv.id = p.version_id) DESC NULLS LAST, sv.version DESC LIMIT 1
		)::text, ' (sem versão)')
		FROM agent_skill ask JOIN skill s ON s.id = ask.skill_id
		WHERE ask.agent_id = $1 AND ask.enabled = TRUE ORDER BY s.name`, agent.ID)
	if err != nil {
		return fmt.Errorf("versions: list agent skills: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("versions: read agent skills: %w", err)
	}
	snap.Skills = append(snap.Skills, names...)
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])

	// Two tasks of one agent can be claimed at once; the unique index on
	// (agent_id, version) makes the loser of the race insert nothing and
	// read the winner's row on the next pass.
	for range 3 {
		var version int
		var latest string
		err := v.DB.QueryRow(ctx, `
			SELECT version, fingerprint FROM ext_agent_version
			WHERE agent_id = $1 ORDER BY version DESC LIMIT 1`, agent.ID).Scan(&version, &latest)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("versions: read latest agent version: %w", err)
		}
		if latest != fingerprint {
			version++
			tag, err := v.DB.Exec(ctx, `
				INSERT INTO ext_agent_version (workspace_id, agent_id, version, fingerprint, snapshot)
				VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
				agent.WorkspaceID, agent.ID, version, fingerprint, raw)
			if err != nil {
				return fmt.Errorf("versions: insert agent version: %w", err)
			}
			if tag.RowsAffected() == 0 {
				continue
			}
		}
		_, err = v.DB.Exec(ctx, `
			INSERT INTO ext_task_agent_version (task_id, workspace_id, agent_id, version)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (task_id) DO UPDATE SET version = EXCLUDED.version`,
			taskID, agent.WorkspaceID, agent.ID, version)
		if err != nil {
			return fmt.Errorf("versions: link task: %w", err)
		}
		return nil
	}
	return errors.New("versions: could not allocate an agent version number")
}
