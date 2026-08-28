#!/usr/bin/env bash
set -euo pipefail

project_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
temporary_dir="$(mktemp -d "${TMPDIR:-/tmp}/seed-audit-smoke.XXXXXX")"
server_pid=""
port="${BENZHI_SMOKE_PORT:-18080}"

cleanup() {
  if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill "$server_pid"
    wait "$server_pid" 2>/dev/null || true
  fi
  if [[ -d "$temporary_dir" ]]; then
    rm -r -- "$temporary_dir"
  fi
}
trap cleanup EXIT INT TERM

cd "$project_dir"
go build -o "$temporary_dir/seed-audit" ./cmd/server
"$temporary_dir/seed-audit" \
  -addr "127.0.0.1:$port" \
  -db "$temporary_dir/smoke.db" \
  >"$temporary_dir/events.log" \
  2>"$temporary_dir/server.log" &
server_pid="$!"

health_response=""
for _ in {1..50}; do
  if health_response="$(curl -fsS "http://127.0.0.1:$port/healthz" 2>/dev/null)"; then
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    echo "server exited before becoming healthy" >&2
    sed -n '1,120p' "$temporary_dir/server.log" >&2
    exit 1
  fi
  sleep 0.1
done

[[ "$health_response" == *'"status":"ok"'* ]] || {
  echo "unexpected health response: $health_response" >&2
  exit 1
}

protocol_response="$(curl -fsS \
  -X POST \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: smoke-protocol-v1' \
  --data-binary '{"protocol_code":"SMOKE","version":1,"effective_from":"2026-01-01","sample_size_per_replicate":100,"required_replicates":[1,2],"observation_days":[7],"qualifying_categories":["normal"],"scale":10000,"rounding_mode":"half-up","dispersion_limit":500,"allow_missing_replicates":false,"retest_rules":{"on_dispersion_exceeded":true,"on_missing_replicate":true},"grade_bands":[{"grade":"fail","min_scaled":0,"max_scaled":7999},{"grade":"pass","min_scaled":8000,"max_scaled":10000}]}' \
  "http://127.0.0.1:$port/v1/protocols")"

[[ "$protocol_response" == *'"digest"'* && "$protocol_response" == *'"version":1'* ]] || {
  echo "unexpected protocol response: $protocol_response" >&2
  exit 1
}

ready_response="$(curl -fsS "http://127.0.0.1:$port/readyz")"
[[ "$ready_response" == *'"status":"ready"'* ]] || {
  echo "unexpected readiness response: $ready_response" >&2
  exit 1
}

echo "smoke test passed: health, SQLite readiness, and protocol registration"
