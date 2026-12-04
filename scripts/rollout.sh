#!/usr/bin/env bash
# Start a rollout and follow it until it ends.
#   HUB=http://localhost:8088 TOKEN=... scripts/rollout.sh hello hello 1.27
# Exit 0 on succeeded, 1 on rolled_back, 2 on a usage or connection problem.
set -euo pipefail

if [ $# -ne 3 ]; then
  echo "usage: HUB=<url> TOKEN=<token> $0 <service> <image> <tag>" >&2
  exit 2
fi
: "${HUB:?set HUB to the hub URL, for example http://localhost:8088}"
: "${TOKEN:?set TOKEN to the hub bearer token}"
service=$1 image=$2 tag=$3

resp=$(curl -sS -w '\n%{http_code}' -X POST "$HUB/rollouts" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"service\":\"$service\",\"image\":\"$image\",\"tag\":\"$tag\"}") || { echo "cannot reach $HUB" >&2; exit 2; }
code=${resp##*$'\n'} body=${resp%$'\n'*}
if [ "$code" != 202 ]; then
  echo "hub said $code: $body" >&2
  exit 2
fi
id=$(printf '%s' "$body" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
echo "started $id"

last=""
while :; do
  st=$(curl -sS "$HUB/rollouts/$id")
  state=$(printf '%s' "$st" | sed -n 's/.*"state":"\([^"]*\)".*/\1/p')
  stage=$(printf '%s' "$st" | sed -n 's/.*"stage":"\([^"]*\)".*/\1/p')
  line="$state ${stage}"
  [ "$line" != "$last" ] && echo "$line" && last=$line
  case $state in
    succeeded) exit 0 ;;
    rolled_back) printf '%s\n' "$st" | sed -n 's/.*"reason":"\([^"]*\)".*/reason: \1/p'; exit 1 ;;
  esac
  sleep "${POLL:-2}"
done
