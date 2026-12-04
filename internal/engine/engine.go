package engine

import (
	"context"
	"errors"

	"github.com/gerardrecinto/deploy-hub/internal/api"
	"github.com/gerardrecinto/deploy-hub/rollout"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// Temporal implements api.Engine on a Temporal client.
type Temporal struct{ C client.Client }

func (e *Temporal) Start(ctx context.Context, rel rollout.Release) (string, error) {
	id := "rollout-" + rel.Service + "-" + rel.Tag
	_, err := e.C.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                       id,
		TaskQueue:                rollout.TaskQueue,
		WorkflowIDReusePolicy:    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_FAIL,
		// Without this the SDK hands back the running workflow instead of an error.
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}, rollout.Rollout, rel)
	var already *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &already) {
		return id, api.ErrExists
	}
	return id, err
}

func (e *Temporal) Status(ctx context.Context, id string) (rollout.Status, error) {
	v, err := e.C.QueryWorkflow(ctx, id, "", rollout.QueryStatus)
	var nf *serviceerror.NotFound
	if errors.As(err, &nf) {
		return rollout.Status{}, api.ErrNotFound
	}
	if err != nil {
		return rollout.Status{}, err
	}
	var st rollout.Status
	return st, v.Get(&st)
}

func (e *Temporal) Approve(ctx context.Context, id string, a rollout.Approval) error {
	err := e.C.SignalWorkflow(ctx, id, "", rollout.SignalApprove, a)
	var nf *serviceerror.NotFound
	if errors.As(err, &nf) {
		return api.ErrNotFound
	}
	return err
}
