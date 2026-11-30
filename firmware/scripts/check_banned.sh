#!/usr/bin/env bash
# Coding standard rules 1 and 3: fail if library code uses a banned identifier.
# Comments are stripped first; library code uses // comments only.
set -euo pipefail
cd "$(dirname "$0")/../lib"
banned='\b(malloc|calloc|realloc|free)[[:space:]]*\(|\bnew[[:space:]]+[A-Za-z_(]|\bdelete[[:space:]]*(\[|[A-Za-z_(])|\b(String|goto|setjmp|longjmp|delay)\b|std::(vector|string|map|list|deque|unordered_map|function)\b'
hits=$(grep -rnE --include='*.h' --include='*.cpp' '' . | sed 's#//.*$##' | grep -E "$banned" || true)
if [ -n "$hits" ]; then
  echo "$hits"
  echo "banned identifiers found (docs/firmware/coding-standard.md rules 1 and 3)" >&2
  exit 1
fi
echo ok
