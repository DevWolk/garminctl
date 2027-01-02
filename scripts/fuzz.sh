#!/usr/bin/env bash
# Run every fuzz test for the given time, 20 seconds by default: go test takes only one
# of them. An input that breaks something stays in testdata/fuzz of its package. Without
# a limit, most of the time goes into making inputs smaller instead of trying new ones.
set -euo pipefail
cd "$(dirname "$0")/.."
failed=0
tests=$(grep -rHoE --include='*_test.go' '^func Fuzz[A-Za-z0-9_]+' internal)
while IFS=: read -r file name; do
  go test "./$(dirname "$file")" -run '^$' -fuzz "^${name#func }\$" -fuzztime "${1:-20s}" -fuzzminimizetime 1x || failed=1
done <<< "$tests"
exit "$failed"
