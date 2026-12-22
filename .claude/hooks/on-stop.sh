#!/usr/bin/env bash
# Claude Code Stop hook: Claude cannot finish while scripts/check.sh fails. Exit 0 lets it stop,
# exit 2 sends it back with stderr. It gives up after three tries so an unfixable check cannot hold
# a session forever. Cloud threads of a claude.ai project never run repo hooks; there CI is the gate.
cd "$CLAUDE_PROJECT_DIR" || exit 2

state=/tmp/check-$(basename "$PWD")
if bash scripts/check.sh > "$state.log" 2>&1 < /dev/null; then
  rm -f "$state.tries"
  exit 0
fi

echo try >> "$state.tries"
if [ "$(wc -l < "$state.tries")" -gt 3 ]; then
  rm -f "$state.tries"
  echo '{"systemMessage": "scripts/check.sh is still failing after three tries"}'
  exit 0
fi

{
  echo "scripts/check.sh failed:"
  tail -n 80 "$state.log" | tail -c 8000
  echo "If a check is wrong or something is unreachable, do not work around it: say what blocks you."
} >&2
echo "Checks failed" # with empty stdout, a "no such file" in stderr reads as a missing hook script
exit 2
