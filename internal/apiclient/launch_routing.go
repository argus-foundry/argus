package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
)

func (c *Client) LaunchPreview(ctx context.Context, task *model.Task) (p launchrouting.Projection, err error) {
	q := url.Values{"backend": {task.Backend}, "project": {task.Project}, "model": {task.Model}, "account": {task.Account},
		"profile": {task.Profile}, "archetype": {task.Archetype}}
	err = c.doJSON(ctx, http.MethodGet, "/api/launch-routing?"+q.Encode(), nil, &p)
	return p, err
}

func (c *Client) LaunchPolicyStatuses(ctx context.Context) ([]launchrouting.PolicyStatus, error) {
	var response struct {
		Policies []launchrouting.PolicyStatus `json:"policies"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/api/launch-routing/policies", nil, &response)
	return response.Policies, err
}

func (c *Client) TaskLaunchRoute(ctx context.Context, id string) (p launchrouting.Projection, err error) {
	err = c.doJSON(ctx, http.MethodGet, "/api/tasks/"+url.PathEscape(id)+"/launch-route", nil, &p)
	return p, err
}
