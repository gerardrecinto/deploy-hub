package rollout

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
)

func run(t *testing.T, f *Sim, rel Release, during func(*testsuite.TestWorkflowEnvironment)) Status {
	t.Helper()
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(Rollout)
	env.RegisterActivity(&Activities{})
	// The workflow calls activities by method name on *Activities; point those names at the fake.
	env.OnActivity("Bump", mockAny, mockAny).Return(func(ctx context.Context, in BumpIn) (BumpOut, error) { return f.Bump(ctx, in) })
	env.OnActivity("Sync", mockAny, mockAny).Return(func(ctx context.Context, s string) error { return f.Sync(ctx, s) })
	env.OnActivity("Health", mockAny, mockAny).Return(func(ctx context.Context, s string) (string, error) { return f.Health(ctx, s) })
	if during != nil {
		during(env)
	}
	env.ExecuteWorkflow(Rollout, rel)
	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var st Status
	require.NoError(t, env.GetWorkflowResult(&st))
	return st
}

func rel() Release {
	return Release{Service: "hello", Image: "hello", Tag: "v2", ApprovalTimeout: time.Hour}
}

func approveAt(d time.Duration, a Approval) func(*testsuite.TestWorkflowEnvironment) {
	return func(env *testsuite.TestWorkflowEnvironment) {
		env.RegisterDelayedCallback(func() { env.SignalWorkflow(SignalApprove, a) }, d)
	}
}

func TestHappyPathPromotesInOrderAfterApproval(t *testing.T) {
	f := NewSim()
	st := run(t, f, rel(), approveAt(time.Minute, Approval{Approve: true, By: "gerard"}))
	require.Equal(t, "succeeded", st.State)
	require.Equal(t, map[string]string{"dev": "v2", "staging": "v2", "prod": "v2"}, f.Tags)
	require.Equal(t, []string{
		"bump:dev:v2", "sync:dev", "bump:staging:v2", "sync:staging", "bump:prod:v2", "sync:prod",
	}, f.Calls)
}

func TestUnhealthyStagingRollsBackDevAndStagingNewestFirstAndNeverTouchesProd(t *testing.T) {
	f := NewSim()
	f.SetHealth("staging", "Degraded")
	st := run(t, f, rel(), nil)
	require.Equal(t, "rolled_back", st.State)
	require.Contains(t, st.Reason, "staging is Degraded")
	require.Equal(t, map[string]string{"dev": "v1", "staging": "v1", "prod": "v1"}, f.Tags)
	require.Equal(t, []string{
		"bump:dev:v2", "sync:dev", "bump:staging:v2", "sync:staging",
		"bump:staging:v1", "sync:staging", "bump:dev:v1", "sync:dev",
	}, f.Calls)
}

func TestRejectionRollsBackAndLeavesProdAlone(t *testing.T) {
	f := NewSim()
	st := run(t, f, rel(), approveAt(time.Minute, Approval{Approve: false, By: "sam"}))
	require.Equal(t, "rolled_back", st.State)
	require.Equal(t, "rejected by sam", st.Reason)
	require.Equal(t, "v1", f.Tags["prod"])
	require.Equal(t, "v1", f.Tags["dev"])
}

func TestApprovalTimeoutRollsBack(t *testing.T) {
	f := NewSim()
	st := run(t, f, rel(), nil)
	require.Equal(t, "rolled_back", st.State)
	require.Equal(t, "approval timed out", st.Reason)
	require.Equal(t, "v1", f.Tags["staging"])
}

func TestSlowRolloutPollsUntilHealthy(t *testing.T) {
	f := NewSim()
	f.SetHealth("dev", "Progressing")
	r := rel()
	r.HealthPoll = time.Minute
	r.HealthTimeout = 10 * time.Minute
	st := run(t, f, r, func(env *testsuite.TestWorkflowEnvironment) {
		env.RegisterDelayedCallback(func() { f.SetHealth("dev", "Healthy") }, 3*time.Minute)
		env.RegisterDelayedCallback(func() { env.SignalWorkflow(SignalApprove, Approval{Approve: true, By: "gerard"}) }, 10*time.Minute)
	})
	require.Equal(t, "succeeded", st.State)
}

func TestHealthTimeoutRollsBack(t *testing.T) {
	f := NewSim()
	f.SetHealth("dev", "Progressing")
	r := rel()
	r.HealthPoll, r.HealthTimeout = time.Minute, 5*time.Minute
	st := run(t, f, r, nil)
	require.Equal(t, "rolled_back", st.State)
	require.Contains(t, st.Reason, "not healthy before timeout")
	require.Equal(t, "v1", f.Tags["dev"])
}

func TestRerunOfSameTagIsANoOpAndRollbackDoesNotRevertIt(t *testing.T) {
	f := NewSim()
	f.Tags["dev"] = "v2" // already on v2 before the rollout
	f.SetHealth("staging", "Degraded")
	st := run(t, f, rel(), nil)
	require.Equal(t, "rolled_back", st.State)
	require.Equal(t, "v2", f.Tags["dev"], "dev was not changed by this rollout, so it is not reverted")
}
