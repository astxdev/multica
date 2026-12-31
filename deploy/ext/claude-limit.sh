#!/usr/bin/env bash
# Reads how much of the Claude subscription is used and stores it for the
# "Relatórios" tab (FORK). Runs as root on the VPS, from claude-limit.timer:
# the probe runs as the daemon's user, with its login, and the reading goes to
# the database of the compose project.
#
# Needs a Claude Code that reports the percentages (2.1.358 does, 2.1.220 does
# not). The event is not a documented interface, so the script fails loudly
# when it changes.
set -euo pipefail

COMPOSE_DIR="${COMPOSE_DIR:-/docker/multica-boqu}"
DAEMON_USER="${DAEMON_USER:-multica}"
CLAUDE_BIN="${CLAUDE_BIN:-/home/$DAEMON_USER/.local/bin/claude}"

# The smallest call there is: cheapest model, no tools, no session on disk, in
# an empty folder. It opens a 5 hour window when none is open.
output=$(runuser -u "$DAEMON_USER" -- env DISABLE_AUTOUPDATER=1 sh -c '
  dir=$(mktemp -d) && cd "$dir" || exit 1
  timeout 90 "$0" -p ok --model haiku --tools "" --system-prompt "Responda apenas ok." \
    --strict-mcp-config --no-session-persistence --output-format stream-json --verbose </dev/null
  status=$?
  cd / && rm -rf "$dir"
  exit $status
' "$CLAUDE_BIN") || echo "claude exited with an error" >&2

# A refused call, at 100%, still carries the reading.
event=$(grep '"type":"rate_limit_event"' <<<"$output" | tail -1 || true)
if [[ "$event" != *unifiedWindows* ]]; then
  echo "no limit percentages from $CLAUDE_BIN" >&2
  exit 1
fi

cd "$COMPOSE_DIR"
docker compose exec -T -e EVENT="$event" postgres \
  sh -c 'psql -q -v ON_ERROR_STOP=1 -v event="$EVENT" -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
INSERT INTO ext_claude_limit (limit_window, utilization, resets_at)
SELECT w.key, (w.value->>'utilization')::real, to_timestamp((w.value->>'resetsAt')::double precision)
FROM jsonb_each(:'event'::jsonb->'rate_limit_info'->'unifiedWindows') w
WHERE w.value ? 'utilization' AND w.value ? 'resetsAt';
DELETE FROM ext_claude_limit WHERE measured_at < now() - interval '90 days';
SQL
