#!/bin/sh
# Open a FORKED copy of a session with the argus-fold prototype loaded.
# The original transcript is never written.
#
#   try.sh                 list the noisiest recent sessions (ids and counts only)
#   try.sh <session-id>    open a forked copy of one
#
# The copy starts with no tools, no MCP servers and no user/project settings, so
# it cannot act as the real coordinator (read its inbox, message workers, run
# hooks) even if you type into it.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
projects="${CLAUDE_CONFIG_DIR:-$HOME/.claude}/projects"

if [ $# -eq 0 ]; then
  echo "deliveries  session-id"
  # shellcheck disable=SC2012
  ls -t "$projects"/*/*.jsonl | head -60 | while read -r f; do
    n=$(tail -c 8000000 "$f" | grep -cE '"content":"(The argus-bridge plugin sent a message:|\[hera from |\[argus\])' || true)
    [ "$n" -gt 0 ] && echo "$n  $(basename "$f" .jsonl)"
  done | sort -rn | head -8
  exit 0
fi

file=$(ls "$projects"/*/"$1".jsonl 2>/dev/null | head -1)
[ -n "$file" ] || { echo "no transcript for session $1 under $projects" >&2; exit 1; }
# --resume looks the id up under the folder the session ran in.
dir=$(grep -m1 -o '"cwd": *"[^"]*"' "$file" | cut -d'"' -f4)
[ -d "$dir" ] || { echo "the session's folder is gone: $dir" >&2; exit 1; }
cd "$dir"
unset ARGUS_TASK_ID
exec env CLAUDE_CODE_NO_FLICKER=1 claude --resume "$1" --fork-session \
  --plugin-dir "$here" --setting-sources "" --strict-mcp-config --tools ""
