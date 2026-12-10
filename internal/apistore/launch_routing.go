package apistore

import (
	"context"

	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
)

func (s *Store) LaunchPreview(ctx context.Context, task *model.Task) (launchrouting.Projection, error) {
	return s.c.LaunchPreview(ctx, task)
}

func (s *Store) LaunchPolicyStatuses(ctx context.Context) ([]launchrouting.PolicyStatus, error) {
	return s.c.LaunchPolicyStatuses(ctx)
}

func (s *Store) TaskLaunchRoute(ctx context.Context, id string) (launchrouting.Projection, error) {
	return s.c.TaskLaunchRoute(ctx, id)
}
