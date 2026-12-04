package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gerardrecinto/deploy-hub/rollout"
	"github.com/stretchr/testify/require"
)

type fakeEngine struct {
	started []rollout.Release
	err     error
	last    rollout.Approval
}

func (f *fakeEngine) Start(_ context.Context, r rollout.Release) (string, error) {
	f.started = append(f.started, r)
	return "rollout-" + r.Service + "-" + r.Tag, f.err
}
func (f *fakeEngine) Status(_ context.Context, id string) (rollout.Status, error) {
	if id != "rollout-hello-v2" {
		return rollout.Status{}, ErrNotFound
	}
	return rollout.Status{State: "waiting_approval", Stage: "prod"}, nil
}
func (f *fakeEngine) Approve(_ context.Context, id string, a rollout.Approval) error {
	f.last = a
	if id != "rollout-hello-v2" {
		return ErrNotFound
	}
	return nil
}

func do(h http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWritesNeedTheToken(t *testing.T) {
	e := &fakeEngine{}
	h := (&Server{Engine: e, Token: "s3cret"}).Handler()
	require.Equal(t, 401, do(h, "POST", "/rollouts", `{"service":"hello","image":"hello","tag":"v2"}`, "").Code)
	require.Equal(t, 401, do(h, "POST", "/rollouts", `{}`, "wrong").Code)
	require.Empty(t, e.started)
}

func TestNoConfiguredTokenRefusesAllWrites(t *testing.T) {
	h := (&Server{Engine: &fakeEngine{}}).Handler()
	require.Equal(t, 401, do(h, "POST", "/rollouts", `{}`, "").Code)
}

func TestStartValidatesAndReturnsID(t *testing.T) {
	e := &fakeEngine{}
	h := (&Server{Engine: e, Token: "t"}).Handler()
	require.Equal(t, 400, do(h, "POST", "/rollouts", `{"service":"hello"}`, "t").Code)
	rec := do(h, "POST", "/rollouts", `{"service":"hello","image":"hello","tag":"v2"}`, "t")
	require.Equal(t, 202, rec.Code)
	require.JSONEq(t, `{"id":"rollout-hello-v2"}`, rec.Body.String())
}

func TestDuplicateStartIs409(t *testing.T) {
	h := (&Server{Engine: &fakeEngine{err: ErrExists}, Token: "t"}).Handler()
	require.Equal(t, 409, do(h, "POST", "/rollouts", `{"service":"hello","image":"hello","tag":"v2"}`, "t").Code)
}

func TestStatusIsPublicAndUnknownIs404(t *testing.T) {
	h := (&Server{Engine: &fakeEngine{}, Token: "t"}).Handler()
	rec := do(h, "GET", "/rollouts/rollout-hello-v2", "", "")
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Body.String(), `"waiting_approval"`)
	require.Equal(t, 404, do(h, "GET", "/rollouts/nope", "", "").Code)
}

func TestApproveNeedsWhoAndToken(t *testing.T) {
	e := &fakeEngine{}
	h := (&Server{Engine: e, Token: "t"}).Handler()
	require.Equal(t, 401, do(h, "POST", "/rollouts/rollout-hello-v2/approve", `{"approve":true,"by":"g"}`, "").Code)
	require.Equal(t, 400, do(h, "POST", "/rollouts/rollout-hello-v2/approve", `{"approve":true}`, "t").Code)
	require.Equal(t, 202, do(h, "POST", "/rollouts/rollout-hello-v2/approve", `{"approve":true,"by":"gerard"}`, "t").Code)
	require.Equal(t, rollout.Approval{Approve: true, By: "gerard"}, e.last)
	require.Equal(t, 404, do(h, "POST", "/rollouts/nope/approve", `{"approve":true,"by":"g"}`, "t").Code)
}

func TestCORSOnlyForTheConfiguredOrigin(t *testing.T) {
	h := (&Server{Engine: &fakeEngine{}, Token: "t", AllowOrigin: "http://localhost:5173"}).Handler()

	req := httptest.NewRequest("OPTIONS", "/rollouts/x/approve", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, 204, rec.Code)
	require.Equal(t, "http://localhost:5173", rec.Header().Get("Access-Control-Allow-Origin"))
	require.Contains(t, rec.Header().Get("Access-Control-Allow-Headers"), "Authorization")

	req = httptest.NewRequest("GET", "/rollouts/rollout-hello-v2", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestNoCORSHeadersByDefault(t *testing.T) {
	h := (&Server{Engine: &fakeEngine{}, Token: "t"}).Handler()
	req := httptest.NewRequest("GET", "/healthz", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}
