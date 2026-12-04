package rollout

import (
	"context"
	"fmt"

	"github.com/gerardrecinto/deploy-hub/internal/argocd"
	"github.com/gerardrecinto/deploy-hub/internal/gitops"
)

// Activities is the real Deployer: git for the desired state, Argo CD for sync and health.
type Activities struct {
	Git     gitops.Repo
	Argo    *argocd.Client
	AppName func(stage string) string // Argo CD application per stage
}

func (a *Activities) Bump(_ context.Context, in BumpIn) (BumpOut, error) {
	prev, err := a.Git.SetTag(in.Stage, in.Image, in.Tag)
	if err != nil {
		return BumpOut{}, err
	}
	return BumpOut{Prev: prev, Changed: prev != in.Tag}, nil
}

func (a *Activities) Sync(ctx context.Context, stage string) error {
	return a.Argo.Sync(ctx, a.AppName(stage))
}

func (a *Activities) Health(ctx context.Context, stage string) (string, error) {
	s, err := a.Argo.Get(ctx, a.AppName(stage))
	if err != nil {
		return "", err
	}
	if s.Sync != "Synced" && s.Health == "Healthy" {
		return "Progressing", nil // old pods are healthy until the new revision lands
	}
	if s.Health == "" {
		return "", fmt.Errorf("empty health for %s", stage)
	}
	return s.Health, nil
}
