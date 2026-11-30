#!/usr/bin/env bash
# Coverage gate over the client and the provider together: most of the
# client is exercised through the provider's acceptance tests.
# internal/kumatest is test scaffolding whose skip branch only runs when
# Uptime Kuma is missing, so it is left out.
set -euo pipefail
threshold="${COVER_THRESHOLD:-85}"
# A test whose Uptime Kuma is missing fails instead of skipping: a skip would
# show up as missing coverage with no explanation.
export UPTIME_KUMA_TEST_STRICT=1
pkgs="$(go list ./internal/... | grep -v '/internal/kumatest' | paste -sd, -)"
go test ./... -race -count=1 -coverprofile=coverage.out -covermode=atomic -coverpkg="$pkgs"
total="$(go tool cover -func=coverage.out | awk '/^total:/ {gsub("%","",$3); print $3}')"
echo "total coverage: ${total}% (gate: ${threshold}%)"
if awk -v t="$total" -v g="$threshold" 'BEGIN{exit !(t < g)}'; then
  echo "COVERAGE GATE FAILED - least covered functions:"
  go tool cover -func=coverage.out | awk '!/^total:/ {v=$3; sub("%","",v); if (v+0 < 100) print}' | sort -t$'\t' -k3 -n | head -40
  exit 1
fi
