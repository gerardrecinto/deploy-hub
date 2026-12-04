#!/usr/bin/env bash
# Local demo with nothing to install except Go, git and the Temporal CLI
# (brew install temporal). Uses a throwaway git repo and a fake Argo CD.
#   scripts/demo.sh          happy path, approves prod
#   scripts/demo.sh fail     staging goes Degraded, watch it unwind
set -euo pipefail
cd "$(dirname "$0")/.."
command -v temporal >/dev/null || { echo "install the Temporal CLI first: brew install temporal" >&2; exit 2; }

work=$(mktemp -d)
pids=()
trap 'kill "${pids[@]}" 2>/dev/null || true; rm -rf "$work"' EXIT

cp -R deploy "$work/deploy"
git -C "$work" init -q -b main
git -C "$work" add .
git -C "$work" -c user.name=demo -c user.email=demo@localhost commit -q -m init

go build -o "$work/hubd" ./cmd/hubd
go build -o "$work/fakeargo" ./cmd/fakeargo

temporal server start-dev --headless --port 7233 >"$work/temporal.log" 2>&1 & pids+=($!); disown
FAIL_APPS=$([ "${1:-}" = fail ] && echo hello-staging || true) ADDR=:8080 "$work/fakeargo" 2>"$work/argo.log" & pids+=($!); disown
for _ in $(seq 60); do temporal operator cluster health >/dev/null 2>&1 && break; sleep 0.5; done

REPO_DIR="$work" ARGOCD_URL=http://localhost:8080 HUB_TOKEN=demo HUB_CORS_ORIGIN=http://localhost:5173 ADDR=:8088 "$work/hubd" 2>"$work/hubd.log" & pids+=($!); disown
for _ in $(seq 40); do curl -sf localhost:8088/healthz >/dev/null && break; sleep 0.25; done

if [ "${1:-}" != fail ]; then
  # approve prod as soon as the rollout asks for it
  ( for _ in $(seq 60); do
      curl -s localhost:8088/rollouts/rollout-hello-1.27 | grep -q waiting_approval && break; sleep 0.5; done
    curl -s -X POST localhost:8088/rollouts/rollout-hello-1.27/approve -H 'Authorization: Bearer demo' \
      -d '{"approve":true,"by":"demo"}' >/dev/null ) &
fi

rc=0
HUB=http://localhost:8088 TOKEN=demo POLL=0.5 scripts/rollout.sh hello hello 1.27 || rc=$?
echo "--- git log"
git -C "$work" log --format='%s'
echo "--- tags now"
grep -H newTag "$work"/deploy/overlays/*/kustomization.yaml | sed "s#$work/deploy/overlays/##"
exit $rc
