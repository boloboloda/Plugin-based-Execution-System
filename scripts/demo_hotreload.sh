#!/usr/bin/env bash
set -euo pipefail

OUT=$(mktemp)
STATE=$(mktemp)
BACKUP_DIR=$(mktemp -d)
FIFO=""
SHELL_PID=""

cleanup() {
    [ -f "$BACKUP_DIR/word-counter" ] && \
        mv "$BACKUP_DIR/word-counter" plugins/bin/word-counter || true
    rm -rf "$BACKUP_DIR" "$OUT" "$STATE"
    [ -n "$FIFO" ] && rm -f "$FIFO"
    [ -n "$SHELL_PID" ] && kill "$SHELL_PID" 2>/dev/null || true
}
trap cleanup EXIT

FIFO=$(mktemp -u)
mkfifo "$FIFO"
./pbes --state-file "$STATE" --timeout 1s shell < "$FIFO" > "$OUT" 2>&1 &
SHELL_PID=$!
exec 3>"$FIFO"

echo "list" >&3
sleep 0.7

mv plugins/bin/word-counter "$BACKUP_DIR/word-counter"
sleep 3.0

echo "list" >&3
sleep 0.3

mv "$BACKUP_DIR/word-counter" plugins/bin/word-counter
sleep 3.0

echo "list" >&3
sleep 0.3
echo "exit" >&3
wait "$SHELL_PID"

grep -qE '\[auto\] plugins/bin/ changed' "$OUT" || {
    echo "FAIL: no [auto] reload notification in shell output" >&2
    cat "$OUT" >&2
    exit 1
}

midsection=$(awk '/^pbes>/{n++} n==2,n==3' "$OUT")
echo "$midsection" | grep -qE '^report[[:space:]]+[^[:space:]]+[[:space:]]+UNSATISFIED' || {
    echo "FAIL: report did not become UNSATISFIED after removal" >&2
    echo "$midsection" >&2
    exit 1
}
echo "$midsection" | grep -qE '^word-counter[[:space:]]+' && {
    echo "FAIL: word-counter table row still present after binary moved out" >&2
    exit 1
}

finalsection=$(awk '/^pbes>/{n++} n==3,n==4' "$OUT")
echo "$finalsection" | grep -qE '^word-counter[[:space:]]+[^[:space:]]+[[:space:]]+ENABLED' || {
    echo "FAIL: word-counter did not return to ENABLED after restore" >&2
    exit 1
}
echo "$finalsection" | grep -qE '^report[[:space:]]+[^[:space:]]+[[:space:]]+ENABLED' || {
    echo "FAIL: report did not return to ENABLED" >&2
    exit 1
}

echo "demo_hotreload.sh: OK"
