#!/usr/bin/env bash
set -euo pipefail

STATE=$(mktemp)
OUT1=$(mktemp)
OUT2=$(mktemp)
OUT3=$(mktemp)
OUT4=$(mktemp)
OUT5=$(mktemp)
cleanup() {
    rm -f "$STATE" "$OUT1" "$OUT2" "$OUT3" "$OUT4" "$OUT5"
}
trap cleanup EXIT

PBES="./pbes --state-file $STATE --timeout 1s"

$PBES list | tee "$OUT1"
grep -qE '^report[[:space:]]+[^[:space:]]+[[:space:]]+ENABLED' "$OUT1" \
    || { echo "FAIL: baseline report not ENABLED" >&2; exit 1; }

$PBES disable word-counter

$PBES list | tee "$OUT2"
grep -qE '^report[[:space:]]+[^[:space:]]+[[:space:]]+UNSATISFIED' "$OUT2" \
    || { echo "FAIL: report did not cascade to UNSATISFIED" >&2; exit 1; }

$PBES info report | tee "$OUT3"
grep -q '"dependency_errors"' "$OUT3" \
    || { echo "FAIL: info missing dependency_errors field" >&2; exit 1; }
grep -q 'DepDisabled' "$OUT3" \
    || { echo "FAIL: expected DepDisabled error_type" >&2; exit 1; }

$PBES enable word-counter
$PBES list | tee "$OUT4"
grep -qE '^report[[:space:]]+[^[:space:]]+[[:space:]]+ENABLED' "$OUT4" \
    || { echo "FAIL: report did not recover" >&2; exit 1; }

$PBES run-all --data '{"text":"hello plugin world","name":"reviewer","sleep":3}' | tee "$OUT5"
order=$(awk 'NR>2 && $1~/^(word-counter|report)$/ {print $1}' "$OUT5")
[ "$(echo "$order" | head -1)" = "word-counter" ] \
    || { echo "FAIL: run-all topo order - got: $order" >&2; exit 1; }
[ "$(echo "$order" | tail -1)" = "report" ] \
    || { echo "FAIL: run-all topo order - got: $order" >&2; exit 1; }

echo "demo_deps.sh: OK"
