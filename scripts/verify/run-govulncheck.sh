#!/usr/bin/env bash
# Run govulncheck in text mode and emit its summary on stdout for
# verify-vulnerability-gates.sh. Scanner failure exits non-zero with the error
# on stderr; findings (exit 3) are passed through for the verifier to judge.
set -uo pipefail

OUT="$(mktemp)"
ERR="$(mktemp)"
TOOL_DIR="$(mktemp -d)"
trap 'rm -rf "$OUT" "$ERR" "$TOOL_DIR"' EXIT

# Install the binary instead of `go run`: `go run` collapses subprocess exit
# status 3 (reachable vulnerabilities) into exit status 1, hiding findings behind
# a generic scanner failure.
if ! GOBIN="$TOOL_DIR" go install golang.org/x/vuln/cmd/govulncheck@v1.6.0 >"$ERR" 2>&1; then
  cat "$ERR" >&2
  echo "::error::govulncheck install failed" >&2
  exit 1
fi

set +e
"$TOOL_DIR/govulncheck" ./... >"$OUT" 2>"$ERR"
RC=$?
set -e

if [[ "$RC" -eq 3 ]]; then
  cat "$OUT"
  cat "$ERR" >&2
  exit 0
fi
if [[ "$RC" -ne 0 ]]; then
  cat "$ERR" >&2
  echo "::error::govulncheck scanner failed (exit $RC)" >&2
  exit "$RC"
fi
cat "$OUT"
