// Package rollout is a Temporal workflow that moves one image tag through
// environments with Argo CD, gates prod on a human approval and unwinds on failure.
package rollout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	TaskQueue     = "deploy-hub"
	SignalApprove = "approve"
	QueryStatus   = "status"
)

type Release struct {
	Service         string        `json:"service"`
	Image           string        `json:"image"`
	Tag             string        `json:"tag"`
	Stages          []string      `json:"stages"`        // default dev, staging, prod
	ApproveBefore   string        `json:"approveBefore"` // default prod
	ApprovalTimeout time.Duration `json:"approvalTimeout"`
	HealthTimeout   time.Duration `json:"healthTimeout"`
	HealthPoll      time.Duration `json:"healthPoll"`
}

type Approval struct {
	Approve bool   `json:"approve"`
	By      string `json:"by"`
}

type Event struct {
	Stage  string `json:"stage"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

type Status struct {
	State  string  `json:"state"` // running, waiting_approval, rolling_back, succeeded, rolled_back
	Stage  string  `json:"stage"`
	Reason string  `json:"reason,omitempty"`
	Events []Event `json:"events"`
}

type BumpIn struct{ Stage, Image, Tag string }
type BumpOut struct {
	Prev    string
	Changed bool
}

// Deployer is what the workflow needs from the outside world. Activities implements it.
type Deployer interface {
	Bump(ctx context.Context, in BumpIn) (BumpOut, error)
	Sync(ctx context.Context, stage string) error
	Health(ctx context.Context, stage string) (string, error)
}

func (r *Release) defaults() {
	if len(r.Stages) == 0 {
		r.Stages = []string{"dev", "staging", "prod"}
	}
	if r.ApproveBefore == "" {
		r.ApproveBefore = "prod"
	}
	if r.ApprovalTimeout == 0 {
		r.ApprovalTimeout = 24 * time.Hour
	}
	if r.HealthTimeout == 0 {
		r.HealthTimeout = 10 * time.Minute
	}
	if r.HealthPoll == 0 {
		r.HealthPoll = 15 * time.Second
	}
}

type changed struct {
	stage, prev string
}

// Rollout deploys rel stage by stage. It returns the final status; a rolled back
// release is a normal result, not a workflow error.
func Rollout(ctx workflow.Context, rel Release) (Status, error) {
	rel.defaults()
	st := Status{State: "running"}
	if err := workflow.SetQueryHandler(ctx, QueryStatus, func() (Status, error) { return st, nil }); err != nil {
		return st, err
	}
	approvals := workflow.GetSignalChannel(ctx, SignalApprove)

	act := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second, BackoffCoefficient: 2, MaximumAttempts: 4,
		},
	})
	var d *Activities
	var done []changed
	add := func(stage, action, detail string) {
		st.Events = append(st.Events, Event{Stage: stage, Action: action, Detail: detail})
	}

	fail := func(stage, reason string) (Status, error) {
		st.Reason = reason
		st.State = "rolling_back" // not rolled_back until the unwind has finished
		add(stage, "failed", reason)
		// Disconnected so the unwind still runs when the workflow itself is cancelled.
		dctx, _ := workflow.NewDisconnectedContext(act)
		for i := len(done) - 1; i >= 0; i-- {
			c := done[i]
			st.Stage = c.stage
			var out BumpOut
			if err := workflow.ExecuteActivity(dctx, d.Bump, BumpIn{c.stage, rel.Image, c.prev}).Get(dctx, &out); err != nil {
				add(c.stage, "rollback_error", err.Error())
				continue
			}
			if err := workflow.ExecuteActivity(dctx, d.Sync, c.stage).Get(dctx, nil); err != nil {
				add(c.stage, "rollback_error", err.Error())
				continue
			}
			add(c.stage, "rolled_back", "tag "+c.prev)
		}
		st.Stage = ""
		st.State = "rolled_back"
		return st, nil
	}

	for _, stage := range rel.Stages {
		st.Stage = stage
		if stage == rel.ApproveBefore {
			st.State = "waiting_approval"
			add(stage, "waiting_approval", "")
			ok, who, why := waitApproval(ctx, approvals, rel.ApprovalTimeout)
			if !ok {
				return fail(stage, why)
			}
			st.State = "running"
			add(stage, "approved", who)
		}

		var out BumpOut
		if err := workflow.ExecuteActivity(act, d.Bump, BumpIn{stage, rel.Image, rel.Tag}).Get(ctx, &out); err != nil {
			return fail(stage, "bump: "+err.Error())
		}
		if out.Changed {
			done = append(done, changed{stage, out.Prev})
		}
		add(stage, "bumped", fmt.Sprintf("%s -> %s", out.Prev, rel.Tag))
		if err := workflow.ExecuteActivity(act, d.Sync, stage).Get(ctx, nil); err != nil {
			return fail(stage, "sync: "+err.Error())
		}
		add(stage, "synced", "")

		health, err := waitHealthy(ctx, act, d, stage, rel, func(h string) { add(stage, "waiting", h) })
		if err != nil {
			if ctx.Err() != nil {
				return fail(stage, "cancelled")
			}
			return fail(stage, err.Error())
		}
		add(stage, "healthy", health)
	}
	st.State = "succeeded"
	st.Stage = ""
	return st, nil
}

func waitApproval(ctx workflow.Context, ch workflow.ReceiveChannel, timeout time.Duration) (ok bool, who, why string) {
	tctx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(tctx, timeout)
	var a Approval
	got, timedOut, cancelled := false, false, false
	sel := workflow.NewSelector(ctx)
	sel.AddReceive(ch, func(c workflow.ReceiveChannel, _ bool) { c.Receive(ctx, &a); got = true })
	sel.AddFuture(timer, func(f workflow.Future) {
		if err := f.Get(ctx, nil); err != nil {
			cancelled = true
			return
		}
		timedOut = true
	})
	sel.Select(ctx)
	switch {
	case got && a.Approve:
		return true, a.By, ""
	case got:
		return false, "", "rejected by " + a.By
	case timedOut:
		return false, "", "approval timed out"
	case cancelled || ctx.Err() != nil:
		return false, "", "cancelled"
	}
	return false, "", "approval failed"
}

func waitHealthy(ctx, act workflow.Context, d *Activities, stage string, rel Release, note func(string)) (string, error) {
	deadline := workflow.Now(ctx).Add(rel.HealthTimeout)
	for {
		var h string
		if err := workflow.ExecuteActivity(act, d.Health, stage).Get(ctx, &h); err != nil {
			return "", err
		}
		switch h {
		case "Healthy":
			return h, nil
		case "Degraded", "Missing":
			return "", errors.New(stage + " is " + h)
		}
		if !workflow.Now(ctx).Before(deadline) {
			return "", errors.New(stage + " not healthy before timeout (" + h + ")")
		}
		note(h)
		if err := workflow.Sleep(ctx, rel.HealthPoll); err != nil {
			return "", err
		}
	}
}
