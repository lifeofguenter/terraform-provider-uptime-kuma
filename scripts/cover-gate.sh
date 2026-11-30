#!/usr/bin/env bash
# Coverage gate: every package must be fully covered, the client and the
# provider measured together (much of the client runs through the
# provider's acceptance tests). internal/kumatest is test scaffolding, the
# relay and the skip for a missing instance, so it is left out.
set -euo pipefail
threshold="${COVER_THRESHOLD:-100}"
# A test whose Uptime Kuma is missing fails instead of skipping: a skip would
# show up as missing coverage with no explanation.
export UPTIME_KUMA_TEST_STRICT=1
pkgs="$(go list ./... | grep -v '/internal/kumatest' | paste -sd, -)"
go test ./... -race -count=1 -coverprofile=coverage.out -covermode=atomic -coverpkg="$pkgs"
total="$(go tool cover -func=coverage.out | awk '/^total:/ {gsub("%","",$3); print $3}')"
echo "total coverage: ${total}% (gate: ${threshold}%)"
if awk -v t="$total" -v g="$threshold" 'BEGIN{exit !(t < g)}'; then
  echo "COVERAGE GATE FAILED - uncovered code:"
  go tool cover -func=coverage.out | awk '$3 != "100.0%" && !/^total:/'
  exit 1
fi
