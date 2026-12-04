package apiclient

import (
	"context"
	"net/http"

	"github.com/argus-foundry/argus/internal/model"
)

// ProviderUsage reads cached provider limits without starting any probes.
func (c *Client) ProviderUsage(ctx context.Context) (model.ProviderUsage, error) {
	var out model.ProviderUsage
	err := c.doJSON(ctx, http.MethodGet, "/api/usage", nil, &out)
	return out, err
}
