#!/usr/bin/env bash
# Requires curl and python3. Run after docker compose up -d --build.
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
DEMO_USERNAME="${DEMO_USERNAME:-demo}"
DEMO_PASSWORD="${DEMO_PASSWORD:-logops-demo-only}"

echo "Waiting for services..."
for i in {1..40}; do
  if curl -fsS "$BASE_URL/readyz" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "$BASE_URL/readyz"; echo

login_json=$(python3 -c 'import json,sys; print(json.dumps({"username":sys.argv[1],"password":sys.argv[2]}))' "$DEMO_USERNAME" "$DEMO_PASSWORD")
token=$(curl -fsS "$BASE_URL/api/v1/auth/login" -H 'Content-Type: application/json' --data "$login_json" | python3 -c 'import json,sys;print(json.load(sys.stdin)["access_token"])')

for mode in success decline timeout; do
  trace="demo-${mode}-$(date +%s)-$$"
  echo "Scenario: $mode | trace_id=$trace"
  response=$(curl -fsS "$BASE_URL/api/v1/orders" \
    -H "Authorization: Bearer $token" -H "X-Trace-ID: $trace" \
    -H 'Content-Type: application/json' \
    --data "{\"product\":\"headphones\",\"quantity\":2,\"payment_mode\":\"$mode\"}")
  printf '%s\n' "$response" | python3 -m json.tool
  id=$(printf '%s' "$response" | python3 -c 'import json,sys;print(json.load(sys.stdin)["id"])')
  curl -fsS "$BASE_URL/api/v1/orders/$id" -H "Authorization: Bearer $token" -H "X-Trace-ID: $trace" >/dev/null
done
