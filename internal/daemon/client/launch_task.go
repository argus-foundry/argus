package client

import (
	"errors"
	"fmt"
	"net/rpc"
	"time"

	"github.com/argus-foundry/argus/internal/daemon"
)

// LaunchTask creates and starts one task on the local daemon. A response can
// take longer than a session RPC because it includes Git and backend prelaunch.
func (c *Client) LaunchTask(req daemon.LaunchTaskReq) (daemon.LaunchTaskResp, error) {
	const method = "Daemon.LaunchTask"
	var resp daemon.LaunchTaskResp
	if err := c.callWithTimeout(method, &req, &resp, 2*time.Minute); err != nil {
		var serverErr rpc.ServerError
		if errors.As(err, &serverErr) {
			if string(serverErr) == "rpc: can't find method "+method {
				return daemon.LaunchTaskResp{}, errors.New("running daemon does not support task launch; run argus daemon restart after updating")
			}
			return daemon.LaunchTaskResp{}, err
		}
		// Transport can fail after the daemon received the request. Never
		// retry a non-idempotent create, and don't suggest that it rolled back.
		return daemon.LaunchTaskResp{}, fmt.Errorf("task launch outcome unknown; check the Argus task list before retrying: %w", err)
	}
	return resp, nil
}
