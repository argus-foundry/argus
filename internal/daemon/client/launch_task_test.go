package client

import (
	"encoding/json"
	"net"
	"net/rpc/jsonrpc"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/daemon"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLaunchTaskLostReply(t *testing.T) {
	local, remote := net.Pipe()
	t.Cleanup(func() { _ = local.Close(); _ = remote.Close() })
	testutil.NoError(t, remote.SetReadDeadline(time.Now().Add(5*time.Second)))
	c := &Client{rpc: jsonrpc.NewClient(local)}
	received := make(chan string, 1)
	go func() {
		var req struct{ Method string }
		_ = json.NewDecoder(remote).Decode(&req)
		_ = remote.Close()
		received <- req.Method
	}()

	resp, err := c.LaunchTask(daemon.LaunchTaskReq{Prompt: "test", Project: "demo"})
	testutil.Equal(t, resp, daemon.LaunchTaskResp{})
	testutil.Error(t, err)
	testutil.Contains(t, err.Error(), "outcome unknown")
	testutil.Contains(t, err.Error(), "check the Argus task list before retrying")
	testutil.Equal(t, <-received, "Daemon.LaunchTask")
}
