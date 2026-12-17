-- Publishes every skill that has no version yet as v1, with its current
-- content. From this release on a never-published skill is not delivered to
-- agents (RF-16); without this, agents would lose the skills they already use.
INSERT INTO ext_skill_version (workspace_id, skill_id, version, description, content, files)
SELECT s.workspace_id, s.id, 1, s.description, s.content,
    COALESCE((
        SELECT jsonb_agg(jsonb_build_object('path', f.path, 'content', f.content) ORDER BY f.path)
        FROM skill_file f WHERE f.skill_id = s.id
    ), '[]'::jsonb)
FROM skill s
WHERE NOT EXISTS (SELECT 1 FROM ext_skill_version v WHERE v.skill_id = s.id);
