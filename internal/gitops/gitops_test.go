package gitops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const kust = `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base
images:
  # keep this comment
  - name: hello
    newTag: "v1"
`

func newRepo(t *testing.T) Repo {
	t.Helper()
	dir := t.TempDir()
	for _, s := range []string{"dev", "prod"} {
		p := filepath.Join(dir, "deploy/overlays", s)
		require.NoError(t, os.MkdirAll(p, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(p, "kustomization.yaml"), []byte(kust), 0o644))
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	return Repo{Dir: dir, Overlays: "deploy/overlays"}
}

func log(t *testing.T, r Repo) []string {
	c := exec.Command("git", "log", "--format=%s")
	c.Dir = r.Dir
	out, err := c.Output()
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

func TestSetTagEditsOnlyTheTagKeepsCommentsAndCommits(t *testing.T) {
	r := newRepo(t)
	prev, err := r.SetTag("dev", "hello", "v2")
	require.NoError(t, err)
	require.Equal(t, "v1", prev)
	got, _ := os.ReadFile(filepath.Join(r.Dir, "deploy/overlays/dev/kustomization.yaml"))
	require.Contains(t, string(got), `newTag: "v2"`)
	require.Contains(t, string(got), "# keep this comment")
	require.Equal(t, []string{"dev: set hello to v2", "init"}, log(t, r))
	tag, _ := r.Tag("prod", "hello")
	require.Equal(t, "v1", tag, "other stages untouched")
}

func TestSetTagSameValueMakesNoCommit(t *testing.T) {
	r := newRepo(t)
	prev, err := r.SetTag("dev", "hello", "v1")
	require.NoError(t, err)
	require.Equal(t, "v1", prev)
	require.Equal(t, []string{"init"}, log(t, r))
}

func TestRollbackIsAForwardCommitNotAHistoryRewrite(t *testing.T) {
	r := newRepo(t)
	_, _ = r.SetTag("dev", "hello", "v2")
	_, err := r.SetTag("dev", "hello", "v1")
	require.NoError(t, err)
	require.Equal(t, []string{"dev: set hello to v1", "dev: set hello to v2", "init"}, log(t, r))
}

func TestUnknownImageIsAnError(t *testing.T) {
	r := newRepo(t)
	_, err := r.SetTag("dev", "nope", "v2")
	require.ErrorContains(t, err, `no images entry named "nope"`)
}

func TestTheShippedOverlaysAreEditable(t *testing.T) {
	r := newRepo(t)
	for _, s := range []string{"dev", "staging", "prod"} {
		src, err := os.ReadFile(filepath.Join("..", "..", "deploy", "overlays", s, "kustomization.yaml"))
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Join(r.Dir, "deploy/overlays", s), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(r.Dir, "deploy/overlays", s, "kustomization.yaml"), src, 0o644))
	}
	prev, err := r.SetTag("staging", "hello", "1.27")
	require.NoError(t, err)
	require.Equal(t, "1.26", prev)
	got, _ := os.ReadFile(filepath.Join(r.Dir, "deploy/overlays/staging/kustomization.yaml"))
	require.Contains(t, string(got), `newName: nginxinc/nginx-unprivileged`)
	require.Contains(t, string(got), `newTag: "1.27"`)
	require.Contains(t, string(got), "count: 2", "replicas untouched")
}

func TestFailedCommitLeavesTheFileUntouchedSoARetryIsNotFooled(t *testing.T) {
	r := newRepo(t)
	require.NoError(t, os.RemoveAll(filepath.Join(r.Dir, ".git"))) // git add will now fail
	_, err := r.SetTag("dev", "hello", "v2")
	require.Error(t, err)
	tag, _ := r.Tag("dev", "hello")
	require.Equal(t, "v1", tag, "file restored, so a retry sees the real previous tag")
}

func TestStrayGitDirInTheEnvironmentIsIgnored(t *testing.T) {
	r := newRepo(t)
	t.Setenv("GIT_DIR", t.TempDir())
	_, err := r.SetTag("dev", "hello", "v2")
	require.NoError(t, err)
	require.NoError(t, os.Unsetenv("GIT_DIR")) // so the test's own git calls look at r.Dir
	require.Equal(t, []string{"dev: set hello to v2", "init"}, log(t, r))
}
