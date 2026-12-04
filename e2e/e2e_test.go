// Package e2e runs the whole thing: a real Temporal dev server, the real worker and
// API, a real git checkout of Kustomize overlays, and a fake Argo CD over HTTP.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gerardrecinto/deploy-hub/internal/api"
	"github.com/gerardrecinto/deploy-hub/internal/argocd"
	"github.com/gerardrecinto/deploy-hub/internal/engine"
	"github.com/gerardrecinto/deploy-hub/internal/gitops"
	"github.com/gerardrecinto/deploy-hub/rollout"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
)

const kust = "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nimages:\n  - name: hello\n    newTag: \"v1\"\n"

type argo struct {
	mu       sync.Mutex
	synced   []string
	degraded map[string]bool
}

func (a *argo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	app := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/sync"), "/api/v1/applications/")
	if r.Method == http.MethodPost {
		a.synced = append(a.synced, app)
		w.Write([]byte("{}"))
		return
	}
	h := "Healthy"
	if a.degraded[app] {
		h = "Degraded"
	}
	fmt.Fprintf(w, `{"status":{"sync":{"status":"Synced"},"health":{"status":%q}}}`, h)
}

type env struct {
	hub  *httptest.Server
	argo *argo
	repo gitops.Repo
}

func setup(t *testing.T) env {
	t.Helper()
	dev, err := testsuite.StartDevServer(context.Background(), testsuite.DevServerOptions{ClientOptions: &client.Options{}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dev.Stop() })
	c := dev.Client()

	dir := t.TempDir()
	for _, s := range []string{"dev", "staging", "prod"} {
		p := filepath.Join(dir, "deploy/overlays", s)
		require.NoError(t, os.MkdirAll(p, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(p, "kustomization.yaml"), []byte(kust), 0o644))
	}
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", a...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	repo := gitops.Repo{Dir: dir, Overlays: "deploy/overlays"}

	ar := &argo{degraded: map[string]bool{}}
	as := httptest.NewServer(ar)
	t.Cleanup(as.Close)

	w := worker.New(c, rollout.TaskQueue, worker.Options{})
	w.RegisterWorkflow(rollout.Rollout)
	w.RegisterActivity(&rollout.Activities{
		Git: repo, Argo: &argocd.Client{BaseURL: as.URL, Token: "t"},
		AppName: func(s string) string { return "hello-" + s },
	})
	require.NoError(t, w.Start())
	t.Cleanup(w.Stop)

	hub := httptest.NewServer((&api.Server{Engine: &engine.Temporal{C: c}, Token: "tok"}).Handler())
	t.Cleanup(hub.Close)
	return env{hub, ar, repo}
}

func (e env) post(t *testing.T, path string, body any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", e.hub.URL+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e env) waitState(t *testing.T, id, want string) rollout.Status {
	t.Helper()
	var st rollout.Status
	require.Eventually(t, func() bool {
		resp, err := http.Get(e.hub.URL + "/rollouts/" + id)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		st = rollout.Status{}
		_ = json.NewDecoder(resp.Body).Decode(&st)
		return st.State == want
	}, 30*time.Second, 100*time.Millisecond, "waiting for state %s, last %+v", want, st)
	return st
}

func (e env) tags(t *testing.T) map[string]string {
	m := map[string]string{}
	for _, s := range []string{"dev", "staging", "prod"} {
		v, err := e.repo.Tag(s, "hello")
		require.NoError(t, err)
		m[s] = v
	}
	return m
}

var body = map[string]any{"service": "hello", "image": "hello", "tag": "v2", "healthPoll": int64(50 * time.Millisecond)}

func TestPromoteThroughApproval(t *testing.T) {
	e := setup(t)
	code, out := e.post(t, "/rollouts", body)
	require.Equal(t, 202, code)
	id := out["id"].(string)

	e.waitState(t, id, "waiting_approval")
	require.Equal(t, map[string]string{"dev": "v2", "staging": "v2", "prod": "v1"}, e.tags(t), "prod waits for a human")

	code, _ = e.post(t, "/rollouts", body)
	require.Equal(t, 409, code, "same service and tag cannot start twice")

	code, _ = e.post(t, "/rollouts/"+id+"/approve", map[string]any{"approve": true, "by": "gerard"})
	require.Equal(t, 202, code)
	st := e.waitState(t, id, "succeeded")
	require.Equal(t, map[string]string{"dev": "v2", "staging": "v2", "prod": "v2"}, e.tags(t))
	require.Equal(t, []string{"hello-dev", "hello-staging", "hello-prod"}, e.argo.synced)
	require.Contains(t, st.Events, rollout.Event{Stage: "prod", Action: "approved", Detail: "gerard"})
}

func TestDegradedStagingUnwindsInGit(t *testing.T) {
	e := setup(t)
	e.argo.mu.Lock()
	e.argo.degraded["hello-staging"] = true
	e.argo.mu.Unlock()
	_, out := e.post(t, "/rollouts", body)
	id := out["id"].(string)
	st := e.waitState(t, id, "rolled_back")
	require.Contains(t, st.Reason, "staging is Degraded")
	require.Equal(t, map[string]string{"dev": "v1", "staging": "v1", "prod": "v1"}, e.tags(t))

	cmd := exec.Command("git", "log", "--format=%s")
	cmd.Dir = e.repo.Dir
	logOut, err := cmd.Output()
	require.NoError(t, err)
	require.Equal(t, "dev: set hello to v1\nstaging: set hello to v1\nstaging: set hello to v2\ndev: set hello to v2\ninit\n", string(logOut),
		"rollback unwinds staging then dev (newest commit last) and adds commits, history is not rewritten")
}
