#!/usr/bin/env bash
# End-to-end smoke test. Works with or without OPENAI_API_KEY.
# Usage: ./scripts/smoke-test.sh   (after `make docker-up`)

set -e
BASE="${BASE:-http://localhost:8080}"

echo "=== 1. Health ==="
curl -sS "$BASE/health" | jq .

echo
echo "=== 2. Create suite from examples/customer_support_suite.json ==="
SUITE=$(curl -sS -X POST "$BASE/suites" \
  -H "Content-Type: application/json" \
  -d @examples/customer_support_suite.json)
echo "$SUITE" | jq '{id, name, model, cases: (.cases | length)}'
SUITE_ID=$(echo "$SUITE" | jq -r .id)

echo
echo "=== 3. List suites ==="
curl -sS "$BASE/suites" | jq '.suites | map({id, name})'

echo
echo "=== 4. Get suite ==="
curl -sS "$BASE/suites/$SUITE_ID" | jq '{name, cases: (.cases | map(.name))}'

echo
echo "=== 5. Run suite (first run) ==="
RUN1=$(curl -sS -X POST "$BASE/suites/$SUITE_ID/run")
echo "$RUN1" | jq '{id, total_cases, passed, failed, pass_rate}'

echo
echo "=== 6. Per-case detail ==="
echo "$RUN1" | jq '.results | map({name: .case_name, passed, latency_ms, scores: (.scores | map({type, passed, reason}))})'

echo
echo "=== 7. Run suite again to build history ==="
curl -sS -X POST "$BASE/suites/$SUITE_ID/run" | jq '{id, pass_rate}'

echo
echo "=== 8. Run history (drift tracking) ==="
curl -sS "$BASE/suites/$SUITE_ID/runs" | jq '.runs | map({id, pass_rate, started_at})'

echo
echo "Done."
