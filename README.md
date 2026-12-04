# deploy-hub

**Live demo:** https://gerardrecinto.github.io/deploy-hub/ . Step through five recorded runs of the workflow: promote, slow rollout, bad staging, rejected, nobody answers.

[![ci](https://github.com/gerardrecinto/deploy-hub/actions/workflows/ci.yml/badge.svg)](https://github.com/gerardrecinto/deploy-hub/actions/workflows/ci.yml)

A small internal deploy platform. You post a release (`hello`, tag `1.27`). It goes to dev, then staging, then waits for a person before prod. Each stage is a git commit on a Kustomize overlay, an Argo CD sync, and a wait for Healthy. If anything fails, is rejected or times out, the stages it changed go back to their old tag.

| Part | What | Tested how |
|---|---|---|
| `rollout/` | Temporal workflow in Go: stages, health polling on a timer, approval signal with timeout, rollback saga, `status` query | Temporal test env, 7 tests |
| `internal/gitops/` | Edits `newTag` in an overlay's `kustomization.yaml` and commits. Keeps comments. | real `git` in a temp repo |
| `internal/argocd/` | Sync and health over Argo CD's REST API | `httptest` server |
| `internal/api/`, `cmd/hubd/` | HTTP API and worker in one binary, bearer token on writes | `httptest`, plus e2e |
| `e2e/` | Real Temporal dev server, real worker, API, git repo, fake Argo CD | `go test ./e2e` |
| `web/` | React and TypeScript page: replays recorded runs, or follows a live one | vitest |
| `deploy/` | Kustomize base, three overlays, Argo CD ApplicationSet | `kubectl kustomize` in CI |
| `charts/deploy-hub/` | Helm chart for the hub itself | `helm lint` and `template` in CI |
| `vars/`, `src/`, `Jenkinsfile` | Jenkins shared library step `deployHub` (Groovy) | Groovy test, 10 checks |
| `terraform/` | ECR with immutable tags and scan on push, GitHub OIDC push role | `fmt` and `validate` in CI |
| `scripts/` | `rollout.sh` (start and follow), `demo.sh` (everything local) | shellcheck, run for real |

## Try it

You need Go 1.23, git and the Temporal CLI (`brew install temporal`).

```bash
git clone https://github.com/gerardrecinto/deploy-hub && cd deploy-hub
scripts/demo.sh        # promotes 1.27, approves prod, prints the git log and final tags
scripts/demo.sh fail   # staging reports Degraded, watch the unwind
go test ./... -race    # first run downloads the Temporal dev server
cd web && npm ci && npm test && npm run dev
```

The demo uses a throwaway copy of `deploy/` and a fake Argo CD (`cmd/fakeargo`), so nothing real is touched. To follow a live rollout in the browser, start `hubd` with `HUB_CORS_ORIGIN=http://localhost:5173`, run `npm run dev` in `web/`, and open `http://localhost:5173/?api=http://localhost:8088&id=rollout-hello-1.27`.

## Choices and what they cost

- **Temporal, not a Jenkins job or a script.** A rollout can take hours when it waits for approval. Temporal keeps its place if the worker restarts, and approval, timeout and rollback are ordinary code. Cost: one more service to run. If deploys were always under a minute with no approval, a pipeline stage would be enough.
- **Git is the source of truth, Argo CD applies it.** The hub only edits the tag in git and asks Argo CD to sync. Cost: a deploy is slower than `kubectl set image`, and the hub needs push access to the config repo. In return, every deploy and rollback is a commit someone can read.
- **Rollback is a new commit, not a revert or a force push.** Argo CD tracks a branch, so rewriting history breaks it, and a forward commit leaves an audit trail. Cost: two commits for a failed stage.
- **Rollback only touches stages this run changed.** If dev was already on the new tag, a later failure does not revert it. Covered by a test.
- **No auto-sync on the Applications.** The hub decides when a stage syncs. Cost: if the hub is down nothing deploys. Flip to auto-sync if you want git to be enough.
- **One rollout per service and tag.** The workflow ID is `rollout-<service>-<tag>`, so a double click or a Jenkins retry returns 409 instead of two rollouts racing over the same files. Cost: to redeploy the same tag after a rollback you need a new tag.

## What is and is not verified

Verified: everything in the table's "Tested how" column, locally and in CI. `scripts/demo.sh` was run in both modes. Two bugs that only showed up in the end-to-end run are fixed and have tests: the hub's `git` calls inheriting a `GIT_DIR` from the environment, and a failed commit leaving an edited file behind so a retry reported success.

Not verified: the Argo CD ApplicationSet and the Helm chart were never applied to a real cluster. Terraform was validated, not applied to an AWS account. Argo CD is faked over HTTP in tests, so its real health semantics (for example `Progressing` for a long time) are my reading of its API, not something this repo has seen.

If you run this on ECS instead of Kubernetes, see [ecs-ops](https://github.com/gerardrecinto/ecs-ops).

MIT licensed.
