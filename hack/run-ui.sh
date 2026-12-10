#!/bin/sh
# Runs the WaaS UI here, as built by make build-ui: make run-ui.
#
# Deliveries are kept in memory, and a key is made for the run, so it needs
# nothing else. PORT is where it serves (default 8080); SEED=1 records thirty
# sample deliveries over ten days, across staging and production, a few
# failed, so the page has something to show. LOGIN is a login configuration
# (docs/ui.md, Who may read), to sign in to read; its client secrets come from
# the environment variables it names. Ctrl-C stops it, and its data goes with
# it.
set -eu

port=${PORT:-8080}
keys=$(mktemp -d)
key=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
printf %s "$key" > "$keys/local"

bin/waas-ui --keys-dir "$keys" --port "$port" ${LOGIN:+--login-config "$LOGIN"} &
ui=$!
trap 'kill $ui 2>/dev/null; rm -rf "$keys"' EXIT INT TERM

i=0
until curl -fs "http://localhost:$port/healthz" >/dev/null; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || { echo "run-ui: the UI didn't start" >&2; exit 1; }
  sleep 0.2
done

if [ "${SEED:-}" = 1 ]; then
  services="api billing orders search gateway"
  i=0
  while [ "$i" -lt 30 ]; do
    env=staging; [ $((i % 3)) -eq 0 ] && env=production
    svc=$(echo "$services" | cut -d' ' -f$((i % 5 + 1)))
    status=success; [ $((i % 7)) -eq 3 ] && status=failure
    at=$(date -u -d "-$((i / 3)) day" +%Y-%m-%dT%H:%M:%S.000000 2>/dev/null || date -u -v-$((i / 3))d +%Y-%m-%dT%H:%M:%S.000000)
    curl -fs -o /dev/null -X POST "http://localhost:$port/api/record" \
      -H "Authorization: Bearer $key" -H 'Content-Type: application/json' \
      -d "{\"environment\":\"$env\",\"service\":\"$svc-acme-$env\",\"service_type\":\"backend\",\"status\":\"$status\",\"outcome\":\"built\",\"duration_seconds\":$((60 + i * 7)),\"timestamp\":\"$at\",\"commit_hash\":\"abc$((1000 + i))\",\"commit_author\":\"dev\",\"commit_message\":\"Change $i\",\"run_url\":\"https://ci.example/runs/$i\",\"image_tag\":\"build-$i-sha-abc$((1000 + i))\",\"run_id\":\"$i\",\"triggered_by\":\"dev\"}"
    i=$((i + 1))
  done
  echo "Recorded 30 sample deliveries."
fi

cat <<EOF

The WaaS UI: http://localhost:$port
Its key for this run: $key
Record a delivery, as waas deliver does:
  curl -X POST -H "Authorization: Bearer $key" -H 'Content-Type: application/json' http://localhost:$port/api/record \\
    -d '{"service":"api-staging","environment":"staging","status":"success"}'

EOF
wait "$ui"
